// Jasette — Snapchat helper: turns snapcap's shapes into the helper's
// protocol items. Pure functions (no snapcap import).
//
// snapcap's PlaintextMessage is {content: Uint8Array, isSender, contentType,
// raw}. `raw` is the bundle's delegate record: "keys vary across bundle
// builds; use defensively" (snapcap docs). We look for the known names and
// fall back to a content hash for the id, so that dedupe still works.

import { createHash } from "node:crypto";

export const CONTENT_TEXT = 2;
export const CONTENT_MEDIA = 3;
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

/** The visible text: UTF-8 for text DMs; media get a neutral marker. */
export function textOf(msg) {
  if (msg.contentType === CONTENT_TEXT || msg.contentType === undefined) {
    const t = td.decode(msg.content ?? new Uint8Array());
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
    firstOf(raw, ["creationTimestamp", "serverTimestamp", "serverTimestampMs", "timestamp", "sentTimestamp", "createdAt"], millis) ??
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
  if (msg.contentType === CONTENT_TEXT) kind = "text";
  else if (msg.contentType === CONTENT_MEDIA) kind = "media";
  return {
    conv,
    id,
    sender: sender ?? "",
    from_me: msg.isSender === true,
    time,
    text,
    kind,
    content_type: msg.contentType ?? null,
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
