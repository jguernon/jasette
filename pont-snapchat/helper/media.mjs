// Jasette — Snapchat helper: received photos and videos (chat media).
//
// What Snap's web client does (bundle 9846a…, modules 37379, 83197, 60446,
// 73796 and the BoltResolver), mirrored here:
//   - A message's MessageContent carries `mediaReferenceLists` (field 5):
//     [{mediaReference (field 1): {url: 2, contentObject: 3, mediaListId: 6,
//     mediaType: 8}}]. contentObject is an opaque capability.
//   - contentObject → URL: `https://web.snapchat.com/bolt-http/resolve?co=`
//     + base64url(contentObject) (the resolver's fallback; no cookie, no
//     token: Snap's page fetches it without credentials). A reference may
//     also carry a direct `url`.
//   - The file is AES-256-CBC encrypted; the key (32 bytes) and IV (16) sit
//     in the (end-to-end decrypted) content, twice: as base64 strings
//     {1: key, 2: iv} and as raw bytes {1: key, 2: iv} (snapcap's send side,
//     _media_send.ts, writes both). Base64 keys may end with "\n".
//   - Snaps are a zip of `media~…` and `overlay~…`; chat media are the bare
//     file (JPEG/PNG/WebP/GIF/MP4).
// Everything is parsed defensively (field shapes, not names): Snap changes
// its protobufs without notice.

import { createDecipheriv, createHash } from "node:crypto";
import { inflateRawSync } from "node:zlib";

export const CONTENT_SNAP = 1;
export const CONTENT_EXTERNAL_MEDIA = 3;
export const BOLT_RESOLVE = "https://web.snapchat.com/bolt-http/resolve?co=";
export const MAX_MEDIA = 100 * 1024 * 1024;

// Snap's media types (module 73796): Image 2, Video 3, AnimatedImage 6,
// VideoNoAudio 9; Overlay 1 is the snap's drawing layer.
const VIDEO_TYPES = new Set([3, 9]);
const OVERLAY = 1;

// ---- Protobuf walk ----

function varint(b, i) {
  let v = 0n;
  let shift = 0n;
  for (let n = 0; n < 10 && i < b.length; n++, i++) {
    v |= BigInt(b[i] & 0x7f) << shift;
    shift += 7n;
    if (!(b[i] & 0x80)) return [v, i + 1];
  }
  return undefined;
}

/**
 * A protobuf message as [{f, w, v?, b?, sub?}] (sub: the field parsed as a
 * message when it is one), or undefined when the bytes are not a message.
 */
export function walk(b, depth = 0) {
  if (!b || !b.length || depth > 14) return undefined;
  const out = [];
  let i = 0;
  while (i < b.length) {
    const t = varint(b, i);
    if (!t) return undefined;
    const tag = Number(t[0]);
    const f = tag >>> 3;
    const w = tag & 7;
    if (f === 0) return undefined;
    i = t[1];
    if (w === 0) {
      const v = varint(b, i);
      if (!v) return undefined;
      out.push({ f, w, v: v[0] });
      i = v[1];
    } else if (w === 1 || w === 5) {
      const n = w === 1 ? 8 : 4;
      if (i + n > b.length) return undefined;
      i += n;
    } else if (w === 2) {
      const l = varint(b, i);
      if (!l) return undefined;
      const len = Number(l[0]);
      const k = l[1];
      if (k + len > b.length) return undefined;
      const sub = b.subarray(k, k + len);
      out.push({ f, w, b: sub, sub: walk(sub, depth + 1) });
      i = k + len;
    } else {
      return undefined;
    }
  }
  return out;
}

const field = (node, f) => node?.find((x) => x.f === f);

function* nodes(tree) {
  if (!tree) return;
  yield tree;
  for (const x of tree) if (x.sub) yield* nodes(x.sub);
}

const tdStrict = new TextDecoder("utf-8", { fatal: true });
function asText(b) {
  try {
    return tdStrict.decode(b);
  } catch {
    return undefined;
  }
}

function b64bytes(s) {
  const t = String(s).trim();
  if (!/^[A-Za-z0-9+/_-]+={0,2}$/.test(t)) return undefined;
  return new Uint8Array(Buffer.from(t.replace(/-/g, "+").replace(/_/g, "/"), "base64"));
}

const b64 = (u8) => Buffer.from(u8).toString("base64");
export const b64url = (u8) => b64(u8).replace(/=+$/, "").replace(/\+/g, "-").replace(/\//g, "_");

/** A {1: key, 2: iv} pair, raw bytes or base64 strings, in a node. */
function keyPair(node) {
  const k = field(node, 1);
  const v = field(node, 2);
  if (!k?.b || !v?.b || node.length > 6) return undefined;
  if (k.b.length === 32 && v.b.length === 16) return [k.b, v.b];
  const ks = asText(k.b);
  const vs = asText(v.b);
  if (ks && vs) {
    const kb = b64bytes(ks);
    const vb = b64bytes(vs);
    if (kb?.length === 32 && vb?.length === 16) return [kb, vb];
  }
  return undefined;
}

const URL_RE = /^https:\/\/[A-Za-z0-9.-]+\/[^\s]*$/;

/**
 * Media references, keys and direct URLs found in protobuf bytes (the
 * decrypted content or a MessageContent envelope).
 * → {refs: [{co?: b64, url?: string, type?: number}], keys: [[keyB64, ivB64]]}
 */
export function scan(bytes) {
  const refs = [];
  const keys = [];
  const seenK = new Set();
  const seenR = new Set();
  const addRef = (r) => {
    const id = r.co ?? r.url;
    if (id && !seenR.has(id)) {
      seenR.add(id);
      refs.push(r);
    }
  };
  for (const node of nodes(walk(bytes))) {
    const kp = keyPair(node);
    if (kp) {
      const id = b64(kp[0]) + "|" + b64(kp[1]);
      if (!seenK.has(id)) {
        seenK.add(id);
        keys.push([b64(kp[0]), b64(kp[1])]);
      }
      continue;
    }
    // MediaReference: contentObject (3, bytes) and/or url (2) with a
    // mediaType (8) or mediaListId (6) beside them.
    const co = field(node, 3);
    const url = field(node, 2);
    const mt = field(node, 8);
    const ml = field(node, 6);
    if ((mt?.w === 0 || ml?.w === 0) && (co?.b || url?.b)) {
      const type = mt?.w === 0 ? Number(mt.v) : undefined;
      if (type === OVERLAY) continue;
      const u = url?.b && asText(url.b);
      const r = { type };
      if (co?.b?.length >= 8 && co.b.length <= 4096) r.co = b64(co.b);
      if (u && URL_RE.test(u) && mediaHost(u)) r.url = u;
      if (r.co || r.url) addRef(r);
      continue;
    }
    for (const x of node) {
      if (x.w !== 2 || x.sub) continue;
      const s = x.b.length < 2048 ? asText(x.b) : undefined;
      if (s && URL_RE.test(s) && mediaHost(s)) addRef({ url: s });
    }
  }
  return { refs, keys };
}

// ---- Hosts ----

/** Hosts a media download may touch (the resolver and Snap's CDNs). */
export function mediaHost(u) {
  let h;
  try {
    const p = new URL(u);
    if (p.protocol !== "https:") return false;
    h = p.hostname.toLowerCase();
  } catch {
    return false;
  }
  return (
    h === "snapchat.com" ||
    h.endsWith(".snapchat.com") ||
    h.endsWith(".sc-cdn.net") ||
    h.endsWith(".snapcdn.io") ||
    h.endsWith(".amazonaws.com") ||
    h === "storage.googleapis.com"
  );
}

// ---- Files ----

export function sniff(b) {
  if (!b || b.length < 12) return undefined;
  const s = (i, t) => [...t].every((c, n) => b[i + n] === c.charCodeAt(0));
  if (b[0] === 0xff && b[1] === 0xd8 && b[2] === 0xff) return "image/jpeg";
  if (b[0] === 0x89 && s(1, "PNG")) return "image/png";
  if (s(0, "GIF8")) return "image/gif";
  if (s(0, "RIFF") && s(8, "WEBP")) return "image/webp";
  if (s(4, "ftyp")) {
    const brand = String.fromCharCode(b[8], b[9], b[10], b[11]);
    if (/^(heic|heix|mif1|msf1|hevc)/.test(brand)) return "image/heic";
    if (brand.startsWith("qt")) return "video/quicktime";
    return "video/mp4";
  }
  if (b[0] === 0x50 && b[1] === 0x4b && b[2] === 3 && b[3] === 4) return "application/zip";
  return undefined;
}

export const EXT = {
  "image/jpeg": ".jpg",
  "image/png": ".png",
  "image/gif": ".gif",
  "image/webp": ".webp",
  "image/heic": ".heic",
  "video/mp4": ".mp4",
  "video/quicktime": ".mov",
};

/** AES-256-CBC (PKCS#7), the way Snap encrypts media; undefined if wrong key. */
export function decrypt(data, keyB64, ivB64) {
  try {
    const d = createDecipheriv("aes-256-cbc", Buffer.from(keyB64, "base64"), Buffer.from(ivB64, "base64"));
    return new Uint8Array(Buffer.concat([d.update(data), d.final()]));
  } catch {
    return undefined;
  }
}

/** The `media~` entry of a snap zip (local headers; stored or deflated). */
export function unzipMedia(b) {
  const files = [];
  let i = 0;
  const dv = new DataView(b.buffer, b.byteOffset, b.byteLength);
  while (i + 30 <= b.length && dv.getUint32(i, true) === 0x04034b50) {
    const flags = dv.getUint16(i + 6, true);
    const method = dv.getUint16(i + 8, true);
    let size = dv.getUint32(i + 18, true);
    const nameLen = dv.getUint16(i + 26, true);
    const extraLen = dv.getUint16(i + 28, true);
    const name = Buffer.from(b.subarray(i + 30, i + 30 + nameLen)).toString("utf8");
    const start = i + 30 + nameLen + extraLen;
    if (flags & 8) {
      // Sizes after the data: find them in the central directory.
      size = centralSize(b, name);
      if (size === undefined) break;
    }
    const raw = b.subarray(start, start + size);
    files.push({ name, method, raw });
    i = start + size + (flags & 8 ? 16 : 0);
  }
  const pick = files.find((f) => /^media~/i.test(f.name)) ?? files.find((f) => !/^overlay~/i.test(f.name));
  if (!pick) return undefined;
  if (pick.method === 0) return pick.raw;
  if (pick.method === 8) return new Uint8Array(inflateRawSync(pick.raw));
  return undefined;
}

function centralSize(b, name) {
  const dv = new DataView(b.buffer, b.byteOffset, b.byteLength);
  for (let i = b.length - 46; i >= 0; i--) {
    if (dv.getUint32(i, true) !== 0x02014b50) continue;
    const n = dv.getUint16(i + 28, true);
    if (Buffer.from(b.subarray(i + 46, i + 46 + n)).toString("utf8") === name) return dv.getUint32(i + 20, true);
  }
  return undefined;
}

/** Downloaded bytes → {bytes, mime}: decrypted with the first key that fits, unzipped. */
export function openMedia(data, keys) {
  let out;
  for (const [k, iv] of keys || []) {
    const d = decrypt(data, k, iv);
    if (d && sniff(d)) {
      out = d;
      break;
    }
  }
  if (!out && sniff(data)) out = data; // not encrypted (or a CDN copy in clear)
  if (!out) return undefined;
  if (sniff(out) === "application/zip") {
    const m = unzipMedia(out);
    if (!m || !sniff(m) || sniff(m) === "application/zip") return undefined;
    out = m;
  }
  const mime = sniff(out);
  return mime ? { bytes: out, mime } : undefined;
}

// ---- The reference a message item carries (the attachment's `key`) ----

/** Media of a decrypted message → attachment refs, or [] (not media). */
export function mediaOf(msg, time, conv) {
  const ct = msg.contentType;
  // 3: chat media; 1: a snap — a photo sent from the phone's chat arrives
  // as one too (field 11 of the content, key/IV inside).
  if (ct !== CONTENT_EXTERNAL_MEDIA && ct !== CONTENT_SNAP) return [];
  const { refs, keys } = scan(msg.content ?? new Uint8Array());
  const fromRaw = scanRaw(msg.raw);
  const allRefs = [...refs, ...fromRaw.refs.filter((r) => !refs.some((x) => x.co === r.co && x.url === r.url))];
  const allKeys = [...keys, ...fromRaw.keys];
  // Without a reference in the content: one attachment, resolved at
  // download time from the message's envelope (BatchDeltaSync).
  const list = allRefs.length ? allRefs : [{}];
  return list.map((r, i) => ({
    kind: VIDEO_TYPES.has(r.type) ? "video" : "image",
    mime: VIDEO_TYPES.has(r.type) ? "video/mp4" : "image/jpeg",
    ref: JSON.stringify({ v: 1, i, c: conv, t: time, r: r.co || r.url ? r : undefined, k: allKeys }),
  }));
}

/** Keys and content objects in the bundle's raw record (Embind shapes). */
export function scanRaw(raw, depth = 0, acc = { refs: [], keys: [] }, seen = new Set()) {
  if (!raw || typeof raw !== "object" || depth > 6 || seen.has(raw)) return acc;
  seen.add(raw);
  const u8 = (v) => (v instanceof Uint8Array || v?.constructor?.name === "Uint8Array" ? new Uint8Array(v) : undefined);
  const key = u8(raw.mediaKey ?? raw.key);
  const iv = u8(raw.mediaIv ?? raw.iv);
  if (key?.length === 32 && iv?.length === 16) acc.keys.push([b64(key), b64(iv)]);
  const co = u8(raw.contentObject);
  if (co?.length >= 8 && co.length <= 4096 && Number(raw.mediaType) !== OVERLAY) {
    acc.refs.push({ co: b64(co), type: raw.mediaType === undefined ? undefined : Number(raw.mediaType) });
  }
  for (const [k, v] of Object.entries(raw)) {
    if (k === "content" || k === "contentObject" || v === null || typeof v !== "object" || u8(v)) continue;
    scanRaw(v, depth + 1, acc, seen);
  }
  return acc;
}

export function parseRef(s) {
  let r;
  try {
    r = JSON.parse(String(s));
  } catch {
    return undefined;
  }
  if (!r || r.v !== 1 || typeof r.c !== "string") return undefined;
  return r;
}

export const nameOf = (s) => createHash("sha256").update(String(s)).digest("hex").slice(0, 32);
