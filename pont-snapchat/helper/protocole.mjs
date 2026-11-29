// Jasette — Snapchat helper: the JSON-lines protocol and error classes.
//
// Pure functions only (no snapcap import), so they can be unit-tested and
// `node --check`ed without the vendored SDK.
//
// Requests (jasette-snapchat → helper), one JSON object per line:
//   {"id":7,"cmd":"conversations","limit":20}
// Replies (helper → bridge), same id:
//   {"id":7,"ok":true,"result":{...}}
//   {"id":7,"ok":false,"error":{"code":"unsupported","message":"..."}}
// Events (helper → bridge), no id:
//   {"ev":"state","state":"ready"}
//   {"ev":"conversation","item":{...}}
//   {"ev":"message","item":{...}}
//   {"ev":"error","code":"locked","message":"..."}
//
// Error codes:
//   unsupported     snapcap cannot do it (or Jasette refuses to): never retry
//   bad_request     malformed command
//   not_logged_in   no session yet
//   auth            cookie refused/expired, SSO/attestation failure: the
//                   bridge stops and asks for a new login (never automatic)
//   locked          « access temporarily disabled », rate limit, lock, ban:
//                   the bridge stops for good until the user logs in again
//   bundle_missing  Snap's web bundle is not installed next to snapcap
//   internal        anything else

export const PROTOCOL_VERSION = 1;

export const CODES = Object.freeze([
  "unsupported",
  "bad_request",
  "not_logged_in",
  "auth",
  "locked",
  "bundle_missing",
  "internal",
]);

export class HelperError extends Error {
  constructor(code, message) {
    super(message);
    this.code = CODES.includes(code) ? code : "internal";
  }
}

export function unsupported(what) {
  return new HelperError(
    "unsupported",
    `Snapchat (snapcap-native) ne permet pas : ${what} / not supported by snapcap-native: ${what}`,
  );
}

// The order matters: a lock is worse than an expired cookie.
const LOCKED = [
  /temporar(il)?y\s+(disabled|locked|unavailable|suspended)/i,
  /access\s+(is\s+)?(temporarily\s+)?(disabled|denied|restricted)/i,
  /account\s+(is\s+)?(locked|suspended|banned|disabled|restricted)/i,
  /\b(locked|suspended|banned)\b/i,
  /too\s+many\s+requests|rate.?limit|\b429\b|RESOURCE_EXHAUSTED/i,
];

const AUTH = [
  /Credentials require exactly one of/i, // snapcap fell through to password login: refused by construction
  /\b40[13]\b/,
  /unauthori[sz]ed|unauthenticated|forbidden|PERMISSION_DENIED/i,
  /attestation|kameleon|BootstrapAttestation|InitializeWebKey/i,
  /\bsso\b|ticket|bearer|auth[_ ]?token|auth slice|session cookie|__Host-sc-a-auth-session/i,
  /login|logged.?out|re-?authenticate/i,
];

const BUNDLE = [/bundle missing|snap-bundle|kameleon\.wasm is still missing|download-bundle|WebAssembly\.|magic word|chat WASM/i];

/** Turns any thrown value into {code, message}. Never leaks a cookie. */
export function classify(err) {
  if (err instanceof HelperError) return { code: err.code, message: scrub(err.message) };
  const text = scrub(String(err?.message ?? err ?? "erreur inconnue"));
  if (BUNDLE.some((r) => r.test(text))) return { code: "bundle_missing", message: text };
  if (LOCKED.some((r) => r.test(text))) return { code: "locked", message: text };
  if (AUTH.some((r) => r.test(text))) return { code: "auth", message: text };
  // Anything else (timeouts, bundle or snapcap bugs) is "internal", also
  // during login/start: the bridge then keeps the session (no wipe) and
  // does not retry on its own. Only Snap refusing (auth) or a lock stops it.
  return { code: "internal", message: text };
}

/** Removes anything that looks like a secret from a message (cookies, bearers). */
export function scrub(text) {
  return String(text)
    .replace(/(__Host-[A-Za-z0-9_-]+|sc-a-[A-Za-z0-9_-]+|[Bb]earer)[=: ]+[^\s;,"']+/g, "$1=…")
    .replace(/[A-Za-z0-9_\-]{48,}/g, "…")
    .slice(0, 600);
}

export function makeWriter(stream) {
  return (obj) => {
    stream.write(JSON.stringify(obj, (_k, v) => (typeof v === "bigint" ? v.toString() : v)) + "\n");
  };
}

/** Validates a request line; throws HelperError("bad_request"). */
export function parseRequest(line) {
  let req;
  try {
    req = JSON.parse(line);
  } catch {
    throw new HelperError("bad_request", "ligne illisible / unreadable line");
  }
  if (!req || typeof req !== "object" || typeof req.cmd !== "string") {
    throw new HelperError("bad_request", "commande sans « cmd » / missing cmd");
  }
  return req;
}

/** Commands Jasette deliberately never implements (no stories, no snaps). */
export const REFUSED = new Map([
  ["send_snap", "les snaps éphémères / disappearing snaps"],
  ["stories", "les stories"],
  ["post_story", "les stories"],
  ["friends_add", "l'ajout d'amis / adding friends"],
  ["password_login", "la connexion par mot de passe / password login"],
]);

// Snap's web page token at page load (auth.refreshToken without
// attestation): POST with the session cookies, the body is the token.
export const SSO_TOKEN_URL = "https://accounts.snapchat.com/accounts/sso?client_id=web-calling-corp--prod";

/** The page-load token (Snap's auth.refreshToken without attestation). */
export async function pageLoadToken(fetchFn) {
  const res = await fetchFn(SSO_TOKEN_URL, {
    method: "POST",
    redirect: "manual",
    headers: { origin: "https://www.snapchat.com", referer: "https://www.snapchat.com/" },
  });
  if (res.status < 200 || res.status >= 300) {
    throw new Error(`accounts/sso HTTP ${res.status}`);
  }
  const tok = (await res.text()).trim();
  if (!/^[A-Za-z0-9._~+/=-]{20,4096}$/.test(tok)) throw new Error("accounts/sso : réponse inattendue / unexpected body");
  return tok;
}

