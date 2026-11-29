// Offline tests: Snap's bearer renewal (fake clock, fake mint).
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { Jeton, isExpired, REFRESH_AFTER_MS, RETRY_FAILED_MS } from "../jeton.mjs";

const E401 = () => new Error("Messaging.grpcCall(BatchDeltaSync) status=401 grpc-status=null");

function horloge() {
  let t = 1_000_000;
  return { now: () => t, avance: (ms) => (t += ms) };
}

test("isExpired: 401s only", () => {
  assert.ok(isExpired(E401()));
  assert.ok(isExpired(new Error("duplex HTTP 401 unauthorized")));
  assert.ok(!isExpired(new Error("Your access is temporarily disabled")));
  assert.ok(!isExpired(new Error("status=429")));
});

test("proactive: due at 50 min, at most once per 50 min, 5 min pause after a failure", async () => {
  const h = horloge();
  let mints = 0;
  let casse = false;
  const j = new Jeton({ now: h.now, mint: async () => { mints++; if (casse) throw new Error("réseau"); } });
  assert.equal(j.due(), false, "no session yet");
  j.issued();
  h.avance(49 * 60_000);
  assert.equal(j.due(), false);
  h.avance(60_000);
  assert.equal(j.due(), true);
  await j.refresh("token_expired");
  assert.equal(mints, 1);
  assert.equal(j.due(), false);
  h.avance(REFRESH_AFTER_MS - 1);
  assert.equal(j.due(), false);
  h.avance(1);
  casse = true;
  await assert.rejects(j.refresh("token_expired"));
  assert.equal(j.due(), false, "pause after a failure");
  h.avance(RETRY_FAILED_MS);
  assert.equal(j.due(), true);
});

test("reactive: 401 → one renewal → the call once more", async () => {
  const h = horloge();
  let mints = 0;
  let frais = false;
  const j = new Jeton({ now: h.now, mint: async () => { mints++; frais = true; } });
  j.issued();
  h.avance(62 * 60_000);
  let appels = 0;
  const r = await j.call(async () => { appels++; if (!frais) throw E401(); return "ok"; });
  assert.equal(r, "ok");
  assert.equal(appels, 2);
  assert.equal(mints, 1);
});

test("reactive: renewal refused → that error (relogin), no loop", async () => {
  const h = horloge();
  let mints = 0;
  const j = new Jeton({ now: h.now, mint: async () => { mints++; const e = new Error("refusé"); e.code = "auth"; throw e; } });
  j.issued();
  let appels = 0;
  await assert.rejects(j.call(async () => { appels++; throw E401(); }), /refusé/);
  assert.equal(appels, 1);
  assert.equal(mints, 1);
});

test("reactive: still 401 after a fresh renewal → not retried again", async () => {
  const h = horloge();
  let mints = 0;
  const j = new Jeton({ now: h.now, mint: async () => { mints++; } });
  j.issued();
  let appels = 0;
  await assert.rejects(j.call(async () => { appels++; throw E401(); }), /401/);
  assert.equal(appels, 2);
  assert.equal(mints, 1);
  // Another call within the minute: no second renewal.
  await assert.rejects(j.call(async () => { appels++; throw E401(); }), /401/);
  assert.equal(mints, 1);
  assert.equal(appels, 3);
  // Concurrent refusals share one renewal.
  h.avance(2 * 60_000);
  let frais = false;
  j.mint = async () => { mints++; await new Promise((r) => setTimeout(r, 10)); frais = true; };
  const f = async () => { if (!frais) throw E401(); return 1; };
  assert.deepEqual(await Promise.all([j.call(f), j.call(f), j.call(f)]), [1, 1, 1]);
  assert.equal(mints, 2);
});

test("reactive: other errors untouched", async () => {
  const j = new Jeton({ mint: async () => assert.fail("no mint") });
  j.issued();
  await assert.rejects(j.call(async () => { throw new Error("Your access is temporarily disabled"); }), /disabled/);
});

// ---- The helper, with the fake client ----

const ICI = dirname(dirname(fileURLToPath(import.meta.url)));
const UA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15";
const COOKIES = [{ name: "__Host-sc-a-auth-session", value: "x", host: "accounts.snapchat.com" }];

function runHelper(t, scenario) {
  const child = spawn(process.execPath, [join(ICI, "index.mjs"), "--fake"], {
    env: { ...process.env, JASETTE_SNAPCHAT_FAUX: scenario },
    stdio: ["pipe", "pipe", "pipe"],
  });
  const lines = [];
  const waiters = [];
  let stderr = "";
  child.stderr.on("data", (d) => (stderr += d));
  createInterface({ input: child.stdout }).on("line", (l) => {
    const o = JSON.parse(l);
    lines.push(o);
    for (const w of [...waiters]) if (w.pred(o)) { waiters.splice(waiters.indexOf(w), 1); w.res(o); }
  });
  let n = 0;
  const wait = (pred) => {
    const hit = lines.find(pred);
    return hit ? Promise.resolve(hit) : new Promise((res) => waiters.push({ pred, res }));
  };
  const timeout = (p) => Promise.race([p, new Promise((_, rej) => setTimeout(() => rej(new Error("timeout")), 5000).unref())]);
  const call = (cmd, fields = {}) => {
    const id = ++n;
    child.stdin.write(JSON.stringify({ id, cmd, ...fields }) + "\n");
    return timeout(wait((o) => o.id === id));
  };
  t.after(() => child.kill());
  return { lines, call, wait: (p) => timeout(wait(p)), stderr: () => stderr };
}

test("helper: a 401 after an hour → renewed, the call succeeds, the session lives", async (t) => {
  const h = runHelper(t, "expire");
  await h.wait((o) => o.ev === "hello");
  assert.equal((await h.call("login", { cookies: COOKIES, user_agent: UA })).ok, true);
  const r = await h.call("conversations");
  assert.equal(r.ok, true, JSON.stringify(r));
  assert.equal(r.result.items.length, 3);
  assert.ok(!h.lines.some((o) => o.ev === "error"));
  assert.match(h.stderr(), /jeton Snap renouvelé/);
  assert.equal((await h.call("conversations")).ok, true);
  assert.equal((h.stderr().match(/jeton Snap renouvelé/g) ?? []).length, 1);
});

test("helper: renewal refused → auth (relogin), stopped, no loop", async (t) => {
  const h = runHelper(t, "expire_mort");
  await h.wait((o) => o.ev === "hello");
  await h.call("login", { cookies: COOKIES, user_agent: UA });
  const r = await h.call("conversations");
  assert.equal(r.error.code, "auth");
  await h.wait((o) => o.ev === "error" && o.code === "auth");
  assert.equal((await h.call("conversations")).error.code, "locked", "stopped: nothing more leaves");
});
