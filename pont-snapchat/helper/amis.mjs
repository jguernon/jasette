// Jasette — Snapchat helper: friends (« Nouveau message ») and incoming
// friend requests. Pure helpers, tested offline (test/amis.test.mjs).

import { runInContext } from "node:vm";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function isUuid(s) {
  return typeof s === "string" && UUID.test(s);
}

/** A friend for the bridge: id, display name, username. */
export function friendOut(f) {
  return { id: String(f?.userId ?? ""), name: String(f?.displayName || f?.username || ""), username: String(f?.username ?? "") };
}

/** An incoming friend request for the bridge. */
export function requestOut(r) {
  const t = r?.receivedAt instanceof Date ? r.receivedAt.getTime() : Number(r?.receivedAt ?? 0);
  return {
    id: String(r?.fromUserId ?? ""),
    name: String(r?.fromDisplayName || r?.fromUsername || ""),
    username: String(r?.fromUsername ?? ""),
    time: Number.isFinite(t) ? t : 0,
  };
}

export function uuidBytes(u) {
  const hex = u.replace(/-/g, "");
  const out = new Uint8Array(16);
  for (let i = 0; i < 16; i++) out[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16);
  return out;
}

function hexUuid(b) {
  const h = Array.from(b, (x) => (x & 0xff).toString(16).padStart(2, "0")).join("");
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

/** A conversation id as Snap's bundle gives it (string, {str}, {id: bytes}, bytes). */
export function idOf(v) {
  if (!v) return "";
  if (typeof v === "string") return v;
  if (typeof v.str === "string" && v.str) return v.str;
  const b = v.id ?? v;
  if (b && typeof b.length === "number" && b.length === 16) return hexUuid(b);
  return "";
}

// Snap's web enums (module 20606): conversation type ONEONONE = 0;
// creation source ONEONONE = 7.
const ONE_ON_ONE = 0;
const SOURCE_ONE_ON_ONE = 7;

function typeOf(x) {
  const t = x?.conversationType ?? x?.conversationMetadata?.conversationType;
  return typeof t === "object" && t !== null ? t.value : t;
}

/** The 1:1 conversation id among fetchConversationByParticipants' results. */
export function pickOneOnOne(list) {
  for (const x of Array.isArray(list) ? list : []) {
    if (typeOf(x) !== ONE_ON_ONE) continue;
    const id = idOf(x?.conversationId ?? x?.conversationMetadata?.conversationId);
    if (isUuid(id)) return id;
  }
  return "";
}

/**
 * The friend's 1:1 conversation, the way Snap's web client opens a chat
 * with a friend (createConversationForUsers): participants [friend, me];
 * an existing one is read first (fetchConversationByParticipants), else
 * createConversation(participants, "", ONEONONE, ONEONONE) then read again.
 * bundle: { session, realm } of the messaging realm (preparer.sh patch 5).
 */
export async function dmConversation(bundle, self, user) {
  const { session, realm } = bundle ?? {};
  if (!session || !realm?.wreq) throw new Error("session de messagerie Snap absente / no Snap messaging session");
  const S = realm.wreq("56639");
  if (typeof S?.NB !== "function" || typeof S?.cK !== "function") {
    throw new Error("module 56639 de Snap changé / Snap's module 56639 changed");
  }
  const U8 = realm.context ? runInContext("Uint8Array", realm.context) : Uint8Array;
  const ref = (u) => {
    const id = new U8(16);
    id.set(uuidBytes(u));
    return { id, str: u };
  };
  const parts = () => [ref(user), ref(self)];
  let id = pickOneOnOne(await S.NB(session, parts()));
  if (id) return id;
  await S.cK(session, parts(), "", ONE_ON_ONE, SOURCE_ONE_ON_ONE);
  id = pickOneOnOne(await S.NB(session, parts()));
  if (!id) throw new Error("conversation introuvable après création / conversation not found after creation");
  return id;
}

/** The known 1:1 conversation with this user among SyncConversations' summaries. */
export function knownDm(summaries, self, user) {
  for (const s of summaries) {
    const p = (s?.participants ?? []).filter((x) => x !== self);
    if (s?.type !== 13 && p.length === 1 && p[0] === user && s.conversationId) return s.conversationId;
  }
  return "";
}

/**
 * A user's Bitmoji image, built like Snap's web client (bundle module
 * 72004 `v9`: images.bitmoji.com/3d/avatar/<scene>-<avatar>-v1.webp, with
 * Snap's default scene when the user has none). "" without an avatar id.
 */
export function bitmojiUrl(info) {
  const avatar = String(info?.bitmojiAvatarId ?? "");
  if (!/^[A-Za-z0-9_-]{1,80}$/.test(avatar)) return "";
  let scene = String(info?.bitmojiSceneId ?? "");
  if (scene.endsWith("-wc")) scene = scene.slice(0, -3);
  if (!/^[A-Za-z0-9_-]{1,80}$/.test(scene)) scene = "859643639";
  return `https://images.bitmoji.com/3d/avatar/${scene}-${avatar}-v1.webp?ua=2`;
}
