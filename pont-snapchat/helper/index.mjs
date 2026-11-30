#!/usr/bin/env node
// Jasette — EXPERIMENTAL Snapchat helper.
//
// A small Node program that jasette-snapchat (Go) launches and supervises.
// It drives snapcap-native (MIT, https://github.com/codingbutter/snapcap-native,
// pinned commit in package.json), which runs Snap's own web bundle and WASM
// (Fidelius E2EE, kameleon attestation) inside a Node vm + happy-dom.
//
// Usage: node index.mjs --store <file> [--bundle <dir>] [--fake]
//   --store  the snapcap DataStore file (cookies + Snap's sandbox storage),
//            kept by the bridge in <data>/snapchat/ (0600, umask 077 here)
//   --bundle Snap's web bundle folder (downloaded from Snap by the bridge)
//   --fake   offline fake client (faux.mjs): no network at all
//
// Protocol: JSON lines on stdin/stdout, see protocole.mjs. Logs on stderr.
//
// Safety (also enforced by the Go bridge):
//   - cookie only: snapcap is given credentials WITHOUT any identifier, so
//     its password fallback throws before any request; a refused cookie
//     becomes an "auth" error, never a password login;
//   - one client per process, created once; no automatic re-login;
//   - every snapchat.com request spaced by at least 1.5 s (snapcap throttle);
//   - no stories, no snaps, no friend actions; presence set to "Away".

import { createHash } from "node:crypto";
import { createInterface } from "node:readline";
import { existsSync, mkdirSync, readdirSync, readFileSync, renameSync, statSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import {
  HelperError,
  PROTOCOL_VERSION,
  REFUSED,
  classify,
  makeWriter,
  pageLoadToken,
  parseRequest,
  unsupported,
} from "./protocole.mjs";
import { guessSelf, normaliseConversation, normaliseMessage } from "./normaliser.mjs";
import { BOLT_RESOLVE, EXT, MAX_MEDIA, b64url, mediaHost, openMedia, parseRef, scan, sniff } from "./media.mjs";
import { Jeton } from "./jeton.mjs";
import { bitmojiUrl, dmConversation, friendOut, isUuid, knownDm, requestOut } from "./amis.mjs";

process.umask(0o077);

const ICI = dirname(fileURLToPath(import.meta.url));
const SNAPCAP = join(ICI, "vendor", "snapcap-native");
const args = process.argv.slice(2);
const FAKE = args.includes("--fake");
const storeIdx = args.indexOf("--store");
const STORE = storeIdx >= 0 ? args[storeIdx + 1] : undefined;
// Snap's web bundle: downloaded from Snap by the bridge into
// <data>/snapchat/bundle/<version>/ and passed here. snapcap is patched at
// build time (preparer.sh) to read SNAPCAP_BUNDLE_DIR. Without --bundle:
// the dev-only copy in vendor/snapcap-native/vendor/snap-bundle.
const bundleIdx = args.indexOf("--bundle");
const BUNDLE = bundleIdx >= 0 && args[bundleIdx + 1] ? args[bundleIdx + 1] : join(SNAPCAP, "vendor", "snap-bundle");
process.env.SNAPCAP_BUNDLE_DIR = BUNDLE;

const write = makeWriter(process.stdout);
const log = (...a) => process.stderr.write(`[snapchat-helper] ${a.join(" ")}\n`);
const event = (ev, fields = {}) => write({ ev, ...fields });

// Lower bound between two snapchat.com requests inside snapcap (the Go bridge
// also spaces its own commands). Snap's recommended rules come on top.
const GAP_MS = 1500;
const MAX_TEXT = 4000;
const MAX_IMAGE = 15 * 1024 * 1024;
const KEEP_PER_CONV = 200;

// snapcap's `authenticate()` insists on a credentials object; this one has
// no identifier, so `activeIdentifier()` throws before the password login
// can send anything. Frozen: nothing can add a password later.
const NO_PASSWORD = Object.freeze({ password: "" });

let sdk; // the snapcap module (or the fake)
let client; // the one SnapcapClient of this process
let opening; // a login in progress
let stopped = false; // after auth/locked: refuse everything
let unsub;
let unsubFriends;

// Snap's bearer, renewed before its hour is up and once after a 401
// (jeton.mjs). The renewal: snapcap's own cookie → SSO ticket →
// auth.initialize (what authenticate() does at start), then the new bearer
// for the messaging realm's gRPC and the duplex (preparer.sh patches 4, 6).
async function mintFresh(reason) {
  const c = client;
  if (!c) throw new HelperError("not_logged_in", "aucune session / no session");
  if (typeof c._jasetteMint === "function") return c._jasetteMint(reason); // the offline fake
  const ctx = await c._getCtx();
  const { mintAndInitialize } = await import(join(SNAPCAP, "dist", "api", "auth", "mint-and-initialize.js"));
  const { getAuthToken } = await import(join(SNAPCAP, "dist", "api", "auth", "auth-state.js"));
  try {
    await mintAndInitialize(ctx);
  } catch (e) {
    const m = String(e?.message ?? e);
    // No ticket from Snap's SSO (not a 429/5xx): the session cookie is gone.
    if (/couldn't extract bearer/.test(m) && !/status=(429|5\d\d)/.test(m)) {
      throw new HelperError("auth", "Snap a refusé de renouveler le jeton : reconnectez-vous / Snap refused to renew the token: log in again");
    }
    throw new HelperError("internal", `renouvellement du jeton : ${classify(e).message}`);
  }
  const t = getAuthToken(ctx);
  if (t) globalThis.__jasetteDuplexBearer = t;
  await garderCookie();
}

// After a renewal: the session cookie Snap may have just replaced (it does at
// every mint) lives in snapcap's shared in-memory jar; make sure the copy on
// disk is that one, or a restart would present an old, refused cookie.
async function garderCookie() {
  if (!sessionDs) return;
  const disque = etatCookie(sessionDs);
  try {
    const { getOrCreateJar, persistJar } = await import(join(SNAPCAP, "dist", "shims", "cookie-jar.js"));
    const jar = getOrCreateJar(sessionDs);
    const c = (await jar.getCookies("https://accounts.snapchat.com")).find((x) => x.key === "__Host-sc-a-auth-session");
    const memoire = c ? createHash("sha256").update(String(c.value)).digest("hex").slice(0, 12) : "";
    if (memoire && memoire !== disque.empreinte) {
      persistJar(jar, sessionDs);
      log(`cookie de session remplacé par Snap / session cookie replaced by Snap → ${disque.empreinte ?? "absent"} → ${memoire}, enregistré / saved (${texteCookie(etatCookie(sessionDs))})`);
    } else {
      log("cookie de session après renouvellement / session cookie after renewal →", memoire ? `inchangé / unchanged (${memoire})` : "absent en mémoire / missing in memory", "; disque / disk", texteCookie(disque));
    }
  } catch (e) {
    log("cookie de session après renouvellement / session cookie after renewal → vérification impossible / check failed:", classify(e).message);
  }
}
const jeton = new Jeton({ mint: mintFresh, log });
const LOGIN_CMDS = new Set(["hello", "login", "start", "shutdown"]);

function stopAll(err) {
  stopped = true;
  client = undefined;
  jeton.reset();
  try {
    unsub?.();
    if (typeof unsubFriends === "function") unsubFriends();
    else unsubFriends?.unsubscribe?.();
  } catch {
    /* ignore */
  }
  event("error", err);
}

setInterval(() => {
  if (!client || stopped || !jeton.due()) return;
  jeton.refresh("token_expired").catch((e) => {
    const err = classify(e);
    log("renouvellement du jeton / token renewal:", err.code, err.message);
    if (err.code === "auth" || err.code === "locked") stopAll(err);
  });
}, 60_000).unref();
let selfId; // our Snap user id, learned from our own messages or the list
const names = new Map(); // userId → display name
const history = new Map(); // conv → [{...item}] oldest → newest
const seen = new Set(); // conv|id
const summaries = new Map(); // conv → snapcap ConversationSummary (for BatchDeltaSync)
let sessionUa = "";

function snapBundleReady() {
  const media = join(BUNDLE, "static.snapchat.com/accounts/_next/static/media");
  const chat = join(BUNDLE, "cf-st.sc-cdn.net/dw");
  try {
    if (!readdirSync(media).some((f) => f.startsWith("kameleon.") && f.endsWith(".wasm"))) return false;
    return readdirSync(chat).some((f) => f.endsWith(".js") && statSync(join(chat, f)).size > 100_000);
  } catch {
    return false;
  }
}

async function loadSdk() {
  if (sdk) return sdk;
  if (FAKE) {
    const { FakeSnapcapClient } = await import("./faux.mjs");
    const mem = new Map();
    sdk = {
      SnapcapClient: FakeSnapcapClient,
      FileDataStore: class {
        getSync(k) { return mem.get(k); }
        setSync(k, v) { mem.set(k, v); }
      },
    };
    return sdk;
  }
  const entry = join(SNAPCAP, "dist", "index.js");
  if (!existsSync(entry)) {
    throw new HelperError("bundle_missing", "snapcap-native n'est pas installé (lancez preparer.sh) / snapcap-native not installed (run preparer.sh)");
  }
  // The bridge downloads the bundle before launching us. If it is still not
  // there, refuse: snapcap would otherwise try to fetch it by itself.
  if (!snapBundleReady()) {
    throw new HelperError("bundle_missing", "le paquet web de Snap manque / Snap's web bundle is missing");
  }
  sdk = await import(entry);
  return sdk;
}

function versionInfo() {
  let commit = "";
  try {
    commit = JSON.parse(readFileSync(join(ICI, "package.json"), "utf8")).snapcap?.commit ?? "";
  } catch {
    /* no package.json next to us */
  }
  return {
    version: PROTOCOL_VERSION,
    node: process.version,
    snapcap: commit,
    fake: FAKE,
    installed: FAKE || existsSync(join(SNAPCAP, "dist", "index.js")),
    bundle: FAKE || snapBundleReady(),
  };
}

// The login window's cookies → a tough-cookie jar under snapcap's
// "cookie_jar" DataStore key (the key both of snapcap's realms share).
async function seedCookies(ds, cookies) {
  if (FAKE) {
    ds.setSync("cookie_jar", new TextEncoder().encode(JSON.stringify(cookies.map((c) => c.name))));
    return;
  }
  const { CookieJar } = await import("tough-cookie");
  const jar = new CookieJar();
  for (const c of cookies) {
    const host = String(c.host || "").replace(/^\./, "");
    if (!/^([a-z0-9-]+\.)*snapchat\.com$/i.test(host)) continue;
    const hostOnly = c.name.startsWith("__Host-") || !String(c.host).startsWith(".");
    const attrs = ["Path=/", "Secure"];
    if (!hostOnly) attrs.push(`Domain=${host}`);
    if (c.http_only) attrs.push("HttpOnly");
    if (c.expires && Number(c.expires) > 0) attrs.push(`Expires=${new Date(Number(c.expires) * 1000).toUTCString()}`);
    jar.setCookieSync(`${c.name}=${c.value}; ${attrs.join("; ")}`, `https://${host}/`);
  }
  ds.setSync("cookie_jar", new TextEncoder().encode(JSON.stringify(jar.serializeSync())));
}

function hasStoredCookies(ds) {
  const b = ds.getSync("cookie_jar");
  return !!b && b.byteLength > 2;
}

// What snapcap.json holds of the session cookie, for the log (never its value):
// a fingerprint, and when Snap set it. Tells, after a stop, whether the cookie
// was missing, or there and refused; after a renewal, whether Snap replaced it
// and the replacement reached the disk.
let sessionDs; // the DataStore of the open session
function etatCookie(ds) {
  try {
    const b = ds?.getSync("cookie_jar");
    if (!b || b.byteLength <= 2) return { present: false };
    const jar = JSON.parse(new TextDecoder().decode(b));
    const c = (jar.cookies ?? []).find((x) => x.key === "__Host-sc-a-auth-session" && x.value);
    if (!c) return { present: false };
    return { present: true, empreinte: createHash("sha256").update(String(c.value)).digest("hex").slice(0, 12), cree: c.creation ?? "?" };
  } catch {
    return { present: false, illisible: true };
  }
}
function texteCookie(e) {
  if (e.illisible) return "illisible / unreadable";
  return e.present ? `présent / present (${e.empreinte}, ${e.cree})` : "absent / missing";
}

async function open(req, fresh) {
  if (stopped) throw new HelperError("locked", "session arrêtée / session stopped");
  if (client) throw new HelperError("bad_request", "une session est déjà ouverte (une seule par compte) / a session is already open (one per account)");
  if (opening) throw new HelperError("bad_request", "connexion déjà en cours / login already in progress");
  const ua = String(req.user_agent || "");
  if (!ua.startsWith("Mozilla/")) throw new HelperError("bad_request", "user_agent manquant / missing user_agent");
  if (!STORE && !FAKE) throw new HelperError("bad_request", "--store manquant / missing --store");
  opening = (async () => {
    const lib = await loadSdk();
    const ds = new lib.FileDataStore(STORE);
    if (fresh) {
      const cookies = Array.isArray(req.cookies) ? req.cookies : [];
      if (!cookies.some((c) => c && c.name === "__Host-sc-a-auth-session" && c.value)) {
        throw new HelperError("bad_request", "cookie __Host-sc-a-auth-session absent : reconnectez-vous / missing session cookie: log in again");
      }
      await seedCookies(ds, cookies);
    } else if (!hasStoredCookies(ds)) {
      throw new HelperError("not_logged_in", "aucune session enregistrée / no saved session");
    }
    const avant = etatCookie(ds);
    log("cookie de session enregistré / saved session cookie →", texteCookie(avant));
    const c = new lib.SnapcapClient({
      dataStore: ds,
      credentials: NO_PASSWORD,
      browser: { userAgent: ua },
      throttle: {
        rules: [
          ...(lib.RECOMMENDED_THROTTLE_RULES ?? []),
          { match: /^https:\/\/([a-z0-9-]+\.)*snapchat\.com\//, minIntervalMs: GAP_MS },
        ],
      },
    });
    try {
      await c.authenticate();
    } catch (e) {
      const err = classify(e);
      // snapcap's warm path (the cookie) failed silently, then it fell to the
      // password login we never give: say which of the two it was.
      if (/Credentials require exactly one of/i.test(err.message)) {
        throw new HelperError(
          "auth",
          avant.present
            ? `Snap a refusé le cookie de session enregistré (${avant.empreinte}, ${avant.cree}) / Snap refused the saved session cookie`
            : "aucun cookie de session enregistré / no saved session cookie",
        );
      }
      throw new HelperError(err.code, err.message);
    }
    sessionDs = ds;
    // authenticate() always mints a fresh bearer from the cookies (never a
    // saved one): its age starts now.
    jeton.issued();
    try {
      c.setStatus?.("Away"); // no « online » broadcast, no typing pulses unless asked
    } catch {
      /* older bundle builds */
    }
    try {
      for (const f of await c.friends.list()) names.set(f.userId, f.displayName || f.username || "");
    } catch (e) {
      log("friends.list:", classify(e).message);
    }
    client = c;
    sessionUa = ua;
    unsub = c.messaging.on("message", onMessage);
    // A friend request pushed into Snap's user state (no polling here).
    try {
      unsubFriends = c.friends.on?.("request:received", (r) => {
        const item = requestOut(r);
        if (item.id) event("friend_request", { item });
      });
    } catch (e) {
      log("friends.on:", classify(e).message);
    }
    event("state", { state: "ready" });
    void watchDuplex(ds, ua);
    return { ok: true };
  })();
  try {
    return await opening;
  } finally {
    opening = undefined;
  }
}

// Live push rides Snap's duplex WebSocket (opened by snapcap's messaging
// realm with the session's bearer). If Snap refuses that handshake: ONE
// more try, with a token taken the way Snap's web page takes it at page
// load (POST accounts.snapchat.com/accounts/sso, the session cookies,
// response body = token), then Snap's own client reconnects once. Still
// refused: say it (bridge log), history and sending keep working; never
// more attempts.
const DUPLEX_WAIT_MS = 20_000;
let duplexRetried = false;

function sleep(ms) {
  return new Promise((r) => {
    const t = setTimeout(r, ms);
    t.unref?.();
  });
}

async function jarFetch(ds, ua) {
  const { makeJarFetch } = await import(join(SNAPCAP, "dist", "transport", "cookies.js"));
  const { getOrCreateJar } = await import(join(SNAPCAP, "dist", "shims", "cookie-jar.js"));
  return makeJarFetch(getOrCreateJar(ds), ua);
}

async function watchDuplex(ds, ua) {
  if (FAKE) return;
  await sleep(DUPLEX_WAIT_MS);
  let d = globalThis.__jasetteDuplex;
  if (!client || stopped || !d || d.open) {
    if (d?.open) log("réception en direct active / live push on");
    return;
  }
  if (d.status === 401 && !duplexRetried && typeof globalThis.__jasetteDuplexRetry === "function") {
    duplexRetried = true;
    try {
      globalThis.__jasetteDuplexBearer = await pageLoadToken(await jarFetch(ds, ua));
      log("duplex refusé : un essai avec le jeton de chargement de page / duplex refused: one try with the page-load token");
      globalThis.__jasetteDuplexRetry();
      await sleep(DUPLEX_WAIT_MS);
      d = globalThis.__jasetteDuplex;
    } catch (e) {
      log("jeton de page / page token:", classify(e).message);
    }
  }
  if (d?.open) {
    log("réception en direct active / live push on");
    return;
  }
  log(`réception en direct refusée par Snap (duplex HTTP ${d?.status}) / live push refused by Snap`);
  event("live", { ok: false, status: d?.status ?? 0 });
}

// ---- Media download ----

let lastFetch = 0;
const MAX_AVATAR = 2 * 1024 * 1024;
async function fetchMedia(url) {
  let u = url;
  for (let hop = 0; hop < 6; hop++) {
    if (!mediaHost(u)) throw new Error(`hôte refusé / host refused: ${new URL(u).hostname}`);
    const wait = lastFetch + GAP_MS - Date.now();
    if (wait > 0) await new Promise((r) => setTimeout(r, wait));
    lastFetch = Date.now();
    // Like Snap's page: a plain GET, no cookie, no token.
    const res = await fetch(u, { redirect: "manual", headers: { "user-agent": sessionUa, accept: "*/*" } });
    if (res.status >= 300 && res.status < 400 && res.headers.get("location")) {
      u = new URL(res.headers.get("location"), u).href;
      continue;
    }
    if (!res.ok) throw new Error(`média HTTP ${res.status} / media HTTP ${res.status}`);
    const len = Number(res.headers.get("content-length") || 0);
    if (len > MAX_MEDIA) throw new Error("fichier trop gros / file too large");
    const buf = new Uint8Array(await res.arrayBuffer());
    if (buf.length > MAX_MEDIA) throw new Error("fichier trop gros / file too large");
    return buf;
  }
  throw new Error("trop de redirections / too many redirects");
}

// The message's MessageContent from Snap's server (BatchDeltaSync of its
// conversation): media references and, for non end-to-end media, the key.
// Matched by time (the decrypted record carries no server id).
async function envelopeMedia(c, ref) {
  const out = { refs: [], keys: [] };
  const ctx = await c._getCtx?.();
  if (!ctx) return out;
  const { fetchEncryptedMessages } = await import(join(SNAPCAP, "dist", "api", "messaging", "reads.js"));
  const summary = summaries.get(ref.c) ?? { conversationId: ref.c, type: 5, participants: selfId ? [selfId] : [] };
  const list = await fetchEncryptedMessages(ctx, [summary], selfId);
  let best;
  for (const m of list) {
    if (m.conversationId && m.conversationId !== ref.c) continue;
    const found = scan(m.envelope ?? new Uint8Array());
    if (!found.refs.length) continue;
    const dt = Math.abs(Number(m.serverTimestampMs ?? 0) - Number(ref.t ?? 0));
    if (!best || dt < best.dt) best = { dt, found };
  }
  if (best && best.dt <= 15 * 60_000) return best.found;
  return out;
}

function onMessage(msg) {
  let item;
  try {
    item = normaliseMessage(msg);
  } catch (e) {
    log("message illisible:", classify(e).message);
    return;
  }
  if (!item) return;
  const key = `${item.conv}|${item.id}`;
  if (seen.has(key)) return;
  seen.add(key);
  if (item.from_me && item.sender) selfId ??= item.sender;
  if (item.sender && !names.has(item.sender)) names.set(item.sender, "");
  item.sender_name = names.get(item.sender) || "";
  const list = history.get(item.conv) ?? [];
  list.push(item);
  list.sort((a, b) => a.time - b.time);
  if (list.length > KEEP_PER_CONV) list.splice(0, list.length - KEEP_PER_CONV);
  history.set(item.conv, list);
  event("message", { item });
}

function need() {
  if (stopped) throw new HelperError("locked", "session arrêtée / session stopped");
  if (!client) throw new HelperError("not_logged_in", "pas de session / not logged in");
  return client;
}

function str(v, what) {
  if (typeof v !== "string" || !v) throw new HelperError("bad_request", `${what} manquant / missing ${what}`);
  return v;
}

// Names of participants who are not friends (Team Snapchat, group members,
// ourselves): one getUsers call for the missing ones, at most once per id.
const asked = new Set();
let selfSent = false;
async function resolveNames(c, list) {
  const ids = new Set(list.flatMap((x) => x.participants || []));
  if (selfId) ids.add(selfId);
  const missing = [...ids].filter((id) => id && !names.get(id) && !asked.has(id));
  if (missing.length && c.friends?.getUsers) {
    missing.forEach((id) => asked.add(id));
    try {
      for (const u of await c.friends.getUsers(missing)) {
        if (u && !u.notFound) names.set(u.userId, u.displayName || u.username || "");
        if (u && u.userId === selfId && !selfSent && (u.username || u.displayName)) {
          selfSent = true;
          event("self", { item: { id: selfId, name: u.displayName || u.username, username: u.username || "" } });
        }
      }
    } catch (e) {
      log("friends.getUsers:", classify(e).message);
    }
  }
}

const handlers = {
  hello: async () => versionInfo(),

  login: (req) => open(req, true),
  start: (req) => open(req, false),

  conversations: async (req) => {
    const c = need();
    const limit = Math.max(1, Math.min(Number(req.limit) || 20, 20));
    const list = await c.messaging.listConversations();
    // The order of SyncConversations (the web client's left panel): most
    // recent first. No history crawl: ids, types and members only.
    selfId ??= req.self || guessSelf(list);
    await resolveNames(c, list.slice(0, limit));
    for (const x of list) if (x?.conversationId) summaries.set(x.conversationId, x);
    const items = list.slice(0, limit).map((x) => normaliseConversation(x, { self: selfId, names }));
    for (const item of items) event("conversation", { item });
    return { items };
  },

  // Only what snapcap already decrypted in this process (history pump at
  // bring-up + live). Never a network call: Snap's history is not crawled.
  messages: async (req) => {
    need();
    const conv = str(req.conv, "conv");
    const limit = Math.max(1, Math.min(Number(req.limit) || 30, 30));
    const before = Number(req.before_time) || Infinity;
    const all = (history.get(conv) ?? []).filter((m) => m.time < before);
    return { items: all.slice(-limit), more: all.length > limit };
  },

  send_text: async (req) => {
    const c = need();
    const conv = str(req.conv, "conv");
    const text = str(req.text, "text");
    if ([...text].length > MAX_TEXT) throw new HelperError("bad_request", `texte trop long (${MAX_TEXT} max) / text too long`);
    const id = await c.messaging.sendText(conv, text);
    return { message_id: id ? String(id) : "" };
  },

  send_image: async (req) => {
    const c = need();
    const conv = str(req.conv, "conv");
    const path = str(req.path, "path");
    const mime = String(req.mime || "");
    if (mime && !/^image\/(png|jpe?g|webp)$/i.test(mime)) throw unsupported(`l'envoi de ${mime} (images PNG/JPEG/WebP seulement)`);
    const st = statSync(path);
    if (!st.isFile() || st.size > MAX_IMAGE) throw new HelperError("bad_request", "image trop grosse ou illisible / image too big or unreadable");
    const caption = typeof req.caption === "string" && req.caption.trim() ? req.caption.trim() : undefined;
    await c.messaging.sendImage(conv, new Uint8Array(readFileSync(path)), caption ? { caption } : undefined);
    return {};
  },

  read: async (req) => {
    const c = need();
    const msg = str(req.msg, "msg");
    if (!/^\d{1,20}$/.test(msg)) {
      throw new HelperError("bad_request", "id de message local, pas un id Snap / local message id, not a Snap id");
    }
    await c.messaging.setRead(str(req.conv, "conv"), msg);
    return {};
  },

  typing: async (req) => {
    const c = need();
    const ms = Math.max(500, Math.min(Number(req.ms) || 3000, 5000));
    try {
      c.setStatus?.("Present");
      await c.messaging.setTyping(str(req.conv, "conv"), ms);
    } finally {
      try {
        c.setStatus?.("Away");
      } catch {
        /* ignore */
      }
    }
    return {};
  },

  // A received photo/video, only when the user's client asks for it:
  // resolve (Snap's bolt resolver), download from Snap's CDN, decrypt
  // (AES-256-CBC, key from the decrypted message), write <dir>/<name>.<ext>.
  download: async (req) => {
    const c = need();
    const ref = parseRef(req.ref);
    if (!ref) throw new HelperError("bad_request", "référence de média illisible / unreadable media reference");
    const dir = str(req.dir, "dir");
    const name = str(req.name, "name");
    if (!/^[a-f0-9]{16,64}$/.test(name)) throw new HelperError("bad_request", "nom de fichier refusé / bad file name");
    let refs = ref.r ? [ref.r] : [];
    let keys = Array.isArray(ref.k) ? ref.k : [];
    if (!refs.length || !keys.length) {
      // Not in the decrypted content: the message's envelope (one
      // BatchDeltaSync for this conversation, like Snap's page).
      const env = await envelopeMedia(c, ref);
      if (!refs.length) refs = env.refs.length > ref.i ? [env.refs[ref.i]] : env.refs.slice(0, 1);
      if (!keys.length) keys = env.keys;
    }
    if (!refs.length) throw new HelperError("internal", "média introuvable dans le message / no media reference in the message");
    let lastErr;
    const urls = [];
    for (const r of refs) {
      // A direct CDN URL first (already resolved), else Snap's resolver.
      if (r.url && mediaHost(r.url)) urls.push(r.url);
      if (r.co) urls.push(BOLT_RESOLVE + b64url(Buffer.from(r.co, "base64")));
    }
    for (const url of urls) {
      try {
        const data = await fetchMedia(url);
        const m = openMedia(data, keys);
        if (!m) throw new Error(keys.length ? "déchiffrement impossible / cannot decrypt" : "clé absente / no key");
        mkdirSync(dir, { recursive: true, mode: 0o700 });
        const path = join(dir, name + (EXT[m.mime] || ".bin"));
        writeFileSync(path + ".tmp", m.bytes, { mode: 0o600 });
        renameSync(path + ".tmp", path);
        return { path, mime: m.mime, size: m.bytes.length };
      } catch (e) {
        lastErr = e;
      }
    }
    throw new HelperError("internal", classify(lastErr).message);
  },
  react: async () => {
    throw unsupported("les réactions / reactions");
  },

  // The bridge asks this after an auth/lock: drop the client, refuse the rest.
  stop: async () => {
    stopped = true;
    try {
      unsub?.();
    } catch {
      /* ignore */
    }
    client = undefined;
    return {};
  },

  // Friends (for « Nouveau message ») and pending received friend requests.
  // refresh: Snap's SyncFriends first (the bridge asks at most once per
  // list refresh, 15 min); otherwise what Snap's state already holds.
  friends: async (req) => {
    const c = need();
    if (req.refresh === true) await c.friends.refresh();
    const snap = await c.friends.snapshot();
    const friends = (snap?.mutuals ?? []).map(friendOut).filter((f) => f.id);
    for (const f of friends) if (f.name) names.set(f.id, f.name);
    const requests = (snap?.received ?? []).map(requestOut).filter((r) => r.id);
    // The requesters' Bitmoji (avatar ids from Snap's user records).
    if (requests.length) {
      try {
        const users = await c.friends.getUsers(requests.map((r) => r.id).slice(0, 25));
        const byId = new Map((users ?? []).map((u) => [u.userId, u]));
        for (const r of requests) {
          const u = byId.get(r.id);
          if (!u) continue;
          if (u.displayName && r.name === r.username) r.name = u.displayName;
          if (!r.username) r.username = u.username || "";
          const url = bitmojiUrl(u.bitmojiPublicInfo);
          if (url) r.avatar_url = url;
        }
      } catch (e) {
        log("friends.getUsers:", classify(e).message);
      }
    }
    // The requests already sent (search_users shows « Demande envoyée »).
    const sent = (snap?.sent ?? []).map((r) => String(r?.toUserId ?? "")).filter(Boolean);
    return { friends, requests, sent };
  },

  // A requester's Bitmoji (public image, no cookie), saved for the bridge.
  avatar: async (req) => {
    need();
    const url = str(req.url, "url");
    if (!url.startsWith("https://images.bitmoji.com/3d/avatar/")) throw new HelperError("bad_request", "adresse d'avatar refusée / avatar URL refused");
    const dir = str(req.dir, "dir");
    const name = str(req.name, "name");
    if (!/^[a-f0-9]{16,64}$/.test(name)) throw new HelperError("bad_request", "nom de fichier refusé / bad file name");
    const wait = lastFetch + GAP_MS - Date.now();
    if (wait > 0) await new Promise((r) => setTimeout(r, wait));
    lastFetch = Date.now();
    const res = await fetch(url, { redirect: "error", headers: { "user-agent": sessionUa, accept: "image/webp,image/*" } });
    if (!res.ok) throw new HelperError("internal", `avatar HTTP ${res.status}`);
    const buf = new Uint8Array(await res.arrayBuffer());
    if (buf.length > MAX_AVATAR) throw new HelperError("internal", "avatar trop gros / avatar too large");
    const mime = sniff(buf);
    if (!/^image\/(webp|png|jpeg)$/.test(mime)) throw new HelperError("internal", "avatar illisible / unreadable avatar");
    mkdirSync(dir, { recursive: true, mode: 0o700 });
    const path = join(dir, name + EXT[mime]);
    writeFileSync(path + ".tmp", buf, { mode: 0o600 });
    renameSync(path + ".tmp", path);
    return { path, mime };
  },

  // « Accepter » on a received friend request: the user's explicit click only.
  accept_friend: async (req) => {
    const c = need();
    const user = str(req.user, "user");
    if (!isUuid(user)) throw new HelperError("bad_request", "id d'utilisateur invalide / invalid user id");
    await c.friends.acceptRequest(user);
    // Snap's friend graph, read again: the accepted request leaves the list.
    try {
      await c.friends.refresh();
    } catch (e) {
      log("friends.refresh:", classify(e).message);
    }
    return {};
  },

  // Snap's own user search (the « Add Friends » box of its web client).
  // Only on the user's tap, rationed by the bridge (amis.go).
  search_users: async (req) => {
    const c = need();
    const text = str(req.text, "text").trim();
    if ([...text].length < 3 || [...text].length > 40) throw new HelperError("bad_request", "3 à 40 caractères / 3 to 40 characters");
    const users = (await c.friends.search(text)) ?? [];
    return { users: users.slice(0, 15).map(friendOut).filter((u) => u.id && u.id !== selfId) };
  },

  // A friend request to a user of that search (Snap's « Add » button).
  add_friend: async (req) => {
    const c = need();
    const user = str(req.user, "user");
    if (!isUuid(user)) throw new HelperError("bad_request", "id d'utilisateur invalide / invalid user id");
    await c.friends.sendRequest(user);
    return {};
  },

  // The 1:1 conversation with a friend: a known one, otherwise resolved or
  // created the way Snap's web client does (amis.mjs dmConversation).
  dm: async (req) => {
    const c = need();
    const user = str(req.user, "user");
    if (!isUuid(user)) throw new HelperError("bad_request", "id d'utilisateur invalide / invalid user id");
    if (!selfId) throw new HelperError("bad_request", "liste pas encore lue / conversation list not read yet");
    const known = knownDm(summaries.values(), selfId, user);
    if (known) return { conv: known, created: false };
    if (typeof c.messaging._jasetteBundle !== "function") throw unsupported("l'ouverture d'une conversation / opening a conversation");
    const conv = await dmConversation(await c.messaging._jasetteBundle(), selfId, user);
    summaries.set(conv, { conversationId: conv, type: 5, participants: [selfId, user] });
    return { conv, created: true };
  },

  shutdown: async () => {
    setTimeout(() => process.exit(0), 10);
    return {};
  },
};

async function handle(line) {
  let req;
  try {
    req = parseRequest(line);
  } catch (e) {
    write({ id: null, ok: false, error: classify(e) });
    return;
  }
  const id = req.id ?? null;
  try {
    if (REFUSED.has(req.cmd)) throw unsupported(REFUSED.get(req.cmd));
    const h = handlers[req.cmd];
    if (!h) throw unsupported(`la commande ${JSON.stringify(req.cmd)}`);
    const result = LOGIN_CMDS.has(req.cmd) ? await h(req) : await jeton.call(() => h(req));
    write({ id, ok: true, result: result ?? {} });
  } catch (e) {
    const err = classify(e);
    write({ id, ok: false, error: err });
    if (err.code === "auth" || err.code === "locked") {
      // Stop at once: no further request leaves this process.
      stopAll(err);
    }
  }
}

process.on("unhandledRejection", (e) => {
  const err = classify(e);
  if (/reading 'setAttribute'/.test(err.message)) {
    // Known snapcap noise: React's DOM module evaluated in the messaging
    // realm, whose document.createElement returns null. Harmless.
    log("bruit connu de snapcap / known snapcap noise:", err.message);
    return;
  }
  log("unhandled:", err.code, err.message);
  // A background rejection mentioning 401 is not proof the session is
  // gone (explicit calls will tell): only a lock stops everything here.
  if (err.code === "locked") {
    stopped = true;
    client = undefined;
    event("error", err);
  }
});

const rl = createInterface({ input: process.stdin, crlfDelay: Infinity });
rl.on("line", (line) => {
  if (line.trim()) void handle(line);
});
rl.on("close", () => process.exit(0));
event("hello", versionInfo());
