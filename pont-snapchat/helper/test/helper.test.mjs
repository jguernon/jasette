// Offline tests of the helper: pure functions + a smoke run with --fake.
// No network: the fake client never opens a socket.
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { classify, scrub } from "../protocole.mjs";
import { pageLoadToken, SSO_TOKEN_URL } from "../protocole.mjs";
import { guessSelf, normaliseConversation, normaliseMessage, uuidFromBytes } from "../normaliser.mjs";

const ICI = dirname(dirname(fileURLToPath(import.meta.url)));
const UA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15";

test("classify: locks, auth, bundle, the rest is internal", () => {
  assert.equal(classify(new Error("Your access is temporarily disabled")).code, "locked");
  assert.equal(classify(new Error("HTTP 429 Too Many Requests")).code, "locked");
  assert.equal(classify(new Error("Credentials require exactly one of: username, email, phone")).code, "auth");
  assert.equal(classify(new Error("gRPC status 401")).code, "auth");
  assert.equal(classify(new Error("BootstrapAttestationSession failed")).code, "auth");
  assert.equal(classify(new Error("Snap bundle missing at /x")).code, "bundle_missing");
  assert.equal(classify(new Error("weird")).code, "internal");
  // A timeout or a snapcap bug while opening is NOT an auth failure.
  assert.equal(classify(new Error("context deadline exceeded")).code, "internal");
  assert.equal(classify(new TypeError("Cannot read properties of null (reading 'setAttribute')")).code, "internal");
});

test("scrub never leaks a cookie", () => {
  const s = scrub("bad cookie __Host-sc-a-auth-session=abcdefSECRET; Bearer eyJhbGciOi.secret");
  assert.ok(!s.includes("SECRET"));
  assert.ok(!s.includes("eyJhbGciOi"));
});

test("normaliseMessage: the server id from the bundle's descriptor", () => {
  const conv = new Uint8Array(16).fill(1);
  const m = normaliseMessage({
    content: new TextEncoder().encode("yo"),
    contentType: 2,
    raw: { descriptor: { conversationId: { id: conv }, messageId: 7301234567890123456n }, senderId: { id: new Uint8Array(16).fill(2) } },
  });
  assert.equal(m.id, "7301234567890123456");
  assert.equal(m.conv, "01010101-0101-0101-0101-010101010101");
  const h = normaliseMessage({ content: new Uint8Array([104]), contentType: 2, raw: { conversationId: "c" } });
  assert.match(h.id, /^h[0-9a-f]{24}$/);
});

test("normaliseMessage: ids, text, time", () => {
  const m = normaliseMessage({
    content: new TextEncoder().encode("allô"),
    isSender: false,
    contentType: 2,
    raw: { conversationId: "c-1", messageId: 42n, senderId: { id: new Uint8Array(16).fill(0xab) }, creationTimestamp: 1780000000n },
  });
  assert.equal(m.conv, "c-1");
  assert.equal(m.id, "42");
  assert.equal(m.text, "allô");
  assert.equal(m.time, 1780000000000);
  assert.equal(m.sender, uuidFromBytes(new Uint8Array(16).fill(0xab)));
  // No id: a stable hash.
  const a = normaliseMessage({ content: new Uint8Array([104, 105]), contentType: 2, raw: { conversationId: "c", creationTimestamp: 5e12 } });
  const b = normaliseMessage({ content: new Uint8Array([104, 105]), contentType: 2, raw: { conversationId: "c", creationTimestamp: 5e12 } });
  assert.equal(a.id, b.id);
  assert.match(a.id, /^h[0-9a-f]{24}$/);
  assert.equal(normaliseMessage({ content: new Uint8Array([1]), contentType: 3, raw: { conversationId: "c" } }).kind, "media");
});

test("normaliseConversation: groups and names", () => {
  const names = new Map([["a", "Alice"], ["b", "Bob"]]);
  const g = normaliseConversation({ conversationId: "x", type: 13, participants: ["me", "a", "b"] }, { self: "me", names });
  assert.equal(g.group, true);
  assert.equal(g.name, "Alice, Bob");
  const d = normaliseConversation({ conversationId: "y", type: 5, participants: ["me", "a"] }, { self: "me", names });
  assert.equal(d.group, false);
  assert.equal(d.name, "Alice");
  const u = normaliseConversation({ conversationId: "z", type: 13, participants: ["me", "a", "q"] }, { self: "me", names });
  assert.equal(u.name, "Alice +1");
  assert.equal(guessSelf([{ participants: ["me", "a"] }, { participants: ["b", "me"] }]), "me");
  assert.equal(guessSelf([{ participants: ["me", "a"] }]), undefined);
});

function runHelper(t, scenario) {
  const child = spawn(process.execPath, [join(ICI, "index.mjs"), "--fake"], {
    env: { ...process.env, JASETTE_SNAPCHAT_FAUX: scenario },
    stdio: ["pipe", "pipe", "inherit"],
  });
  const lines = [];
  const waiters = [];
  createInterface({ input: child.stdout }).on("line", (l) => {
    const o = JSON.parse(l);
    lines.push(o);
    for (const w of [...waiters]) if (w.pred(o)) { waiters.splice(waiters.indexOf(w), 1); w.res(o); }
  });
  let n = 0;
  const wait = (pred) => {
    const hit = lines.find(pred);
    if (hit) return Promise.resolve(hit);
    return new Promise((res) => waiters.push({ pred, res }));
  };
  const call = (cmd, fields = {}) => {
    const id = ++n;
    child.stdin.write(JSON.stringify({ id, cmd, ...fields }) + "\n");
    return wait((o) => o.id === id);
  };
  t.after(() => child.kill());
  const timeout = (p) => Promise.race([p, new Promise((_, rej) => setTimeout(() => rej(new Error("timeout")), 5000).unref())]);
  return { child, lines, wait: (p) => timeout(wait(p)), call: (c, f) => timeout(call(c, f)), close: () => child.stdin.end() };
}

const COOKIES = [{ name: "__Host-sc-a-auth-session", value: "x", host: "accounts.snapchat.com" }];

test("fake smoke: login, conversations, dedupe, messages, unsupported", async (t) => {
  const h = runHelper(t, "ok");
  const hello = await h.wait((o) => o.ev === "hello");
  assert.equal(hello.fake, true);
  assert.equal((await h.call("conversations")).error.code, "not_logged_in");
  assert.equal((await h.call("login", { cookies: [], user_agent: UA })).error.code, "bad_request");
  const r = await h.call("login", { cookies: COOKIES, user_agent: UA });
  assert.equal(r.ok, true, JSON.stringify(r));
  assert.equal((await h.call("login", { cookies: COOKIES, user_agent: UA })).error.code, "bad_request"); // one session
  const convs = await h.call("conversations", { limit: 50 });
  assert.equal(convs.result.items.length, 3);
  assert.deepEqual(convs.result.items.map((c) => [c.name, c.group]), [["Amie Test", false], ["Amie Test, Ami Test", true], ["Ami Test", false]]);
  await h.wait((o) => o.ev === "message" && o.item.conv.startsWith("2222"));
  const msgs = h.lines.filter((o) => o.ev === "message" && o.item.conv.startsWith("1111"));
  assert.equal(msgs.length, 2, "the duplicate history message is dropped");
  const page = await h.call("messages", { conv: "11111111-1111-4111-8111-111111111111" });
  assert.equal(page.result.items.length, 2);
  assert.equal((await h.call("download", { conv: "x" })).error.code, "bad_request"); // no media reference
  assert.equal((await h.call("send_snap", { conv: "x" })).error.code, "unsupported");
  assert.equal((await h.call("stories")).error.code, "unsupported");
  const sent = await h.call("send_text", { conv: "11111111-1111-4111-8111-111111111111", text: "yo" });
  assert.equal(sent.ok, true);
  h.close();
});

test("fake: a lock stops the helper for good", async (t) => {
  const h = runHelper(t, "locked_send");
  await h.call("login", { cookies: COOKIES, user_agent: UA });
  const r = await h.call("send_text", { conv: "c", text: "yo" });
  assert.equal(r.error.code, "locked");
  await h.wait((o) => o.ev === "error" && o.code === "locked");
  assert.equal((await h.call("conversations")).error.code, "locked");
  assert.equal((await h.call("start", { user_agent: UA })).error.code, "locked");
  h.close();
});

test("fake: expired cookie at login is an auth error, never retried", async (t) => {
  const h = runHelper(t, "auth");
  const r = await h.call("login", { cookies: COOKIES, user_agent: UA });
  assert.equal(r.error.code, "auth");
  assert.equal((await h.call("login", { cookies: COOKIES, user_agent: UA })).error.code, "locked");
  h.close();
});

test("pageLoadToken: POST accounts/sso like Snap's page, body = token", async () => {
  let seen;
  const tok = "A".repeat(292);
  const got = await pageLoadToken(async (url, init) => {
    seen = { url, init };
    return { status: 200, text: async () => tok + "\n" };
  });
  assert.equal(got, tok);
  assert.equal(seen.url, SSO_TOKEN_URL);
  assert.equal(seen.init.method, "POST");
  assert.equal(seen.init.redirect, "manual");
  await assert.rejects(pageLoadToken(async () => ({ status: 302, text: async () => "" })), /HTTP 302/);
  await assert.rejects(pageLoadToken(async () => ({ status: 200, text: async () => "<html>x</html>" })), /unexpected/);
});
