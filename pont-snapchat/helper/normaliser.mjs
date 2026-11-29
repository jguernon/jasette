// Jasette — Snapchat helper: turns snapcap's shapes into the helper's
// protocol items. Pure functions (no snapcap import).
//
// snapcap's PlaintextMessage is {content: Uint8Array, isSender, contentType,
// raw}. `raw` is the bundle's delegate record: "keys vary across bundle
// builds; use defensively" (snapcap docs). We look for the known names and
// fall back to a content hash for the id, so that dedupe still works.

import { createHash } from "node:crypto";
import { CONTENT_EXTERNAL_MEDIA, CONTENT_SNAP, mediaOf } from "./media.mjs";

export const CONTENT_TEXT = 2;
export const CONTENT_MEDIA = 3;
export const CONTENT_STATUS = 7;
export const CONV_DM = 5;
export const CONV_GROUP = 13;

const HEX = [..."0123456789abcdef"];

export function uuidFromBytes(b) {
  if (!b || typeof b.length !== "number" || b.length !== 16) return undefined;
  let s = "";
  for (let i = 0; i < 16; i++) {
    const v = Number(b[i]) & 0xff;
    s += HEX[v >> 4] + HEX[v & 15];
    if (i === 3 || i === 5 || i === 7 || i === 9) s += "-";
  }
  return s;
}

/** An id in any of the shapes the bundle uses: string, bigint, number, {id: bytes}, bytes. */
export function idString(v) {
  if (v === undefined || v === null) return undefined;
  if (typeof v === "string") return v || undefined;
  if (typeof v === "bigint") return v.toString();
  if (typeof v === "number" && Number.isFinite(v)) return String(Math.trunc(v));
  if (typeof v === "object") {
    if (typeof v.length === "number" && v.length === 16) return uuidFromBytes(v);
    if ("id" in v) return idString(v.id);
    if ("userId" in v) return idString(v.userId);
    if ("high" in v && "low" in v) return `${v.high}:${v.low}`;
  }
  return undefined;
}

function firstOf(obj, keys, conv = idString) {
  for (const k of keys) {
    if (obj && k in obj) {
      const v = conv(obj[k]);
      if (v !== undefined) return v;
    }
  }
  return undefined;
}

export function millis(v) {
  if (v === undefined || v === null) return undefined;
  let n;
  if (typeof v === "bigint") n = Number(v);
  else if (typeof v === "number") n = v;
  else if (typeof v === "string" && /^\d+$/.test(v)) n = Number(v);
  else if (v instanceof Date) n = v.getTime();
  else if (typeof v === "object" && "toNumber" in v) n = Number(v.toNumber());
  if (!Number.isFinite(n) || n <= 0) return undefined;
  if (n < 1e11) n *= 1000; // seconds
  if (n > 1e15) n = Math.floor(n / 1000); // microseconds
  return Math.floor(n);
}

const td = new TextDecoder("utf-8", { fatal: false });

const tdStrict = new TextDecoder("utf-8", { fatal: true });

/** Reads a protobuf varint at i; returns [value, next] or undefined. */
function varint(b, i) {
  let v = 0;
  let mul = 1;
  for (let n = 0; n < 10 && i < b.length; n++, i++) {
    v += (b[i] & 0x7f) * mul;
    mul *= 128;
    if (!(b[i] & 0x80)) return [v, i + 1];
  }
  return undefined;
}

/**
 * The strings inside a protobuf message, depth first, or undefined when the
 * bytes are not a well-formed message (all of them consumed). Snap wraps some
 * texts (My AI, replies) in a message: the raw bytes then start with field
 * tags and lengths (« \n_\n] ») before the words.
 */
function protoStrings(b, depth = 0) {
  if (depth > 6 || !b.length) return undefined;
  const out = [];
  let i = 0;
  while (i < b.length) {
    const t = varint(b, i);
    if (!t || t[0] === 0) return undefined;
    const [tag, j] = t;
    const field = Math.floor(tag / 8);
    const wire = tag & 7;
    if (field === 0) return undefined;
    if (wire === 0) {
      const v = varint(b, j);
      if (!v) return undefined;
      i = v[1];
    } else if (wire === 1) {
      i = j + 8;
    } else if (wire === 5) {
      i = j + 4;
    } else if (wire === 2) {
      const l = varint(b, j);
      if (!l) return undefined;
      const [len, k] = l;
      if (k + len > b.length) return undefined;
      const sub = b.subarray(k, k + len);
      const inner = protoStrings(sub, depth + 1);
      if (inner && inner.length) out.push(...inner);
      else {
        try {
          const s = tdStrict.decode(sub);
          // eslint-disable-next-line no-control-regex
          if (s.trim() && !/[\u0000-\u0008\u000e-\u001f]/.test(s)) out.push(s);
        } catch {
          /* bytes, not text */
        }
      }
      i = k + len;
    } else {
      return undefined;
    }
  }
  return i === b.length ? out : undefined;
}

/** The visible text: UTF-8 for text DMs; media get a neutral marker. */
export function textOf(msg) {
  if (msg.contentType === CONTENT_TEXT || msg.contentType === undefined) {
    const bytes = msg.content ?? new Uint8Array();
    // Snap frames texts in a protobuf message (e.g. field 2 { field 1: "…" });
    // My AI's suggestions carry several strings: one per line.
    if (bytes.length > 2 && (bytes[0] & 7) === 2 && bytes[0] >> 3 > 0) {
      const parts = protoStrings(bytes);
      if (parts && parts.length) return [...new Set(parts.map((x) => x.trim()))].join("\n");
    }
    const t = td.decode(bytes);
    // A protobuf-framed body would show control characters: keep printable runs.
    // eslint-disable-next-line no-control-regex
    if (/[\u0000-\u0008\u000e-\u001f]/.test(t)) {
      // eslint-disable-next-line no-control-regex
      const runs = t.split(/[\u0000-\u0008\u000e-\u001f�]+/).filter((r) => r.trim().length > 0);
      runs.sort((a, b) => b.length - a.length);
      return runs[0] ?? "";
    }
    return t;
  }
  return "";
}

/**
 * snapcap PlaintextMessage → helper message item.
 * {conv, id, sender, from_me, time, text, kind: "text"|"media"|"other", content_type}
 */
export function normaliseMessage(msg, { now = Date.now() } = {}) {
  const raw = (msg && msg.raw) || {};
  const conv =
    (typeof raw.conversationId === "string" ? raw.conversationId : idString(raw.conversationId)) ??
    idString(raw.descriptor?.conversationId);
  if (!conv) return undefined;
  const text = textOf(msg);
  const time =
    firstOf(raw, ["messageCreationTimestamp", "creationTimestamp", "serverTimestamp", "serverTimestampMs", "timestamp", "sentTimestamp", "createdAt"], millis) ??
    now;
  const sender = firstOf(raw, ["senderId", "senderUserId", "sender", "authorId"]);
  // The bundle's message records carry {descriptor: {conversationId,
  // messageId: bigint}} (Snap's web app reads e.descriptor.messageId);
  // that server id is what setRead wants.
  const desc = raw.descriptor || raw.messageDescriptor;
  let id =
    (desc && typeof desc === "object" ? firstOf(desc, ["messageId", "serverMessageId"]) : undefined) ??
    firstOf(raw, ["serverMessageId", "messageId", "id", "clientMessageId"]);
  if (!id) {
    // No id under any known name: a stable hash, so dedupe still works.
    const h = createHash("sha256");
    h.update(`${conv}|${sender ?? ""}|${time}|${msg.contentType}|`);
    h.update(msg.content ?? new Uint8Array());
    id = "h" + h.digest("hex").slice(0, 24);
  }
  let kind = "other";
  let media = [];
  if (msg.contentType === CONTENT_TEXT) kind = "text";
  else if (msg.contentType === CONTENT_STATUS) kind = "status"; // « saved », screenshot…: not a message
  else if (msg.contentType === CONTENT_EXTERNAL_MEDIA || msg.contentType === CONTENT_SNAP) {
    kind = "media";
    try {
      media = mediaOf(msg, time, conv);
    } catch {
      media = []; // the placeholder text stays
    }
  }
  return {
    conv,
    id,
    sender: sender ?? "",
    from_me: msg.isSender === true,
    time,
    text,
    kind,
    content_type: msg.contentType ?? null,
    ...(media.length ? { media } : {}),
  };
}

/** ConversationSummary (+ friends) → helper conversation item. */
export function normaliseConversation(c, { self, names = new Map() } = {}) {
  const others = (c.participants || []).filter((p) => p && p !== self);
  const members = others.map((id) => ({ id, name: names.get(id) || "" }));
  const group = c.type === CONV_GROUP || others.length > 1;
  const known = members.filter((m) => m.name).map((m) => m.name);
  const unknown = members.length - known.length;
  const name = group
    ? known.join(", ") + (known.length && unknown ? ` +${unknown}` : "")
    : members[0]?.name || "";
  return {
    id: c.conversationId,
    type: c.type ?? null,
    group,
    name,
    members,
  };
}

/**
 * Our own user id when snapcap does not give it: the participant present in
 * every conversation (needs at least two), otherwise undefined.
 */
export function guessSelf(list) {
  if (!Array.isArray(list) || list.length < 2) return undefined;
  let common = new Set(list[0].participants || []);
  for (const c of list.slice(1)) {
    const p = new Set(c.participants || []);
    common = new Set([...common].filter((x) => p.has(x)));
  }
  return common.size === 1 ? [...common][0] : undefined;
}
