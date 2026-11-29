// Offline tests: friends, 1:1 conversation resolution, friend requests.
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { bitmojiUrl, dmConversation, idOf, knownDm, pickOneOnOne, requestOut } from "../amis.mjs";

const ICI = dirname(dirname(fileURLToPath(import.meta.url)));
const UA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15";
const COOKIES = [{ name: "__Host-sc-a-auth-session", value: "x", host: "accounts.snapchat.com" }];
const AMI = "55555555-5555-4555-8555-555555555555";
const MOI = "77777777-7777-4777-8777-777777777777";
const CONV = "44444444-4444-4444-8444-444444444444";

test("pure helpers", () => {
  const bytes = Uint8Array.from(CONV.replace(/-/g, "").match(/../g).map((h) => parseInt(h, 16)));
  assert.equal(idOf({ id: bytes }), CONV);
  assert.equal(idOf({ str: CONV }), CONV);
  assert.equal(pickOneOnOne([{ conversationType: 1, conversationId: CONV }, { conversationType: 0, conversationId: { id: bytes } }]), CONV);
  assert.equal(pickOneOnOne([{ conversationType: { value: 0 }, conversationId: CONV }]), CONV);
  assert.equal(pickOneOnOne([]), "");
  assert.equal(knownDm([{ conversationId: "g", type: 13, participants: [MOI, AMI] }, { conversationId: "d", type: 5, participants: [MOI, AMI] }], MOI, AMI), "d");
  assert.equal(bitmojiUrl({ bitmojiAvatarId: "123_4-s5" }), "https://images.bitmoji.com/3d/avatar/859643639-123_4-s5-v1.webp?ua=2");
  assert.equal(bitmojiUrl({ bitmojiAvatarId: "1", bitmojiSceneId: "42-wc" }), "https://images.bitmoji.com/3d/avatar/42-1-v1.webp?ua=2");
  assert.equal(bitmojiUrl({ bitmojiAvatarId: "../x" }), "");
  assert.equal(bitmojiUrl(undefined), "");
  assert.deepEqual(requestOut({ fromUserId: AMI, fromUsername: "zed", receivedAt: new Date(5) }), { id: AMI, name: "zed", username: "zed", time: 5 });
});

test("dmConversation: reads first, creates like Snap's web client only when absent", async () => {
  const calls = [];
  let exists = false;
  const S = {
    async NB(_s, parts) {
      calls.push(["NB", parts.map((p) => p.str)]);
      return exists ? [{ conversationType: 0, conversationId: CONV }] : [];
    },
    async cK(_s, parts, name, type, source) {
      calls.push(["cK", parts.map((p) => p.str), name, type, source]);
      assert.equal(parts[0].id.length, 16);
      exists = true;
    },
  };
  const bundle = { session: {}, realm: { wreq: () => S } };
  assert.equal(await dmConversation(bundle, MOI, AMI), CONV);
  assert.deepEqual(calls, [["NB", [AMI, MOI]], ["cK", [AMI, MOI], "", 0, 7], ["NB", [AMI, MOI]]]);
  calls.length = 0;
  assert.equal(await dmConversation(bundle, MOI, AMI), CONV);
  assert.deepEqual(calls, [["NB", [AMI, MOI]]], "an existing conversation is never created again");
  await assert.rejects(dmConversation({ session: {}, realm: { wreq: () => ({}) } }, MOI, AMI), /56639/);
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
    return hit ? Promise.resolve(hit) : new Promise((res) => waiters.push({ pred, res }));
  };
  const timeout = (p) => Promise.race([p, new Promise((_, rej) => setTimeout(() => rej(new Error("timeout")), 5000).unref())]);
  const call = (cmd, fields = {}) => {
    const id = ++n;
    child.stdin.write(JSON.stringify({ id, cmd, ...fields }) + "\n");
    return timeout(wait((o) => o.id === id));
  };
  t.after(() => child.kill());
  return { lines, wait: (p) => timeout(wait(p)), call };
}

test("fake: friends, requests with Bitmoji, accept, dm", async (t) => {
  const h = runHelper(t, "demande");
  await h.wait((o) => o.ev === "hello");
  assert.equal((await h.call("login", { cookies: COOKIES, user_agent: UA })).ok, true);
  await h.call("conversations", { limit: 20 });
  const f = (await h.call("friends", { refresh: true })).result;
  assert.deepEqual(f.friends.map((x) => x.name), ["Amie Test", "Ami Test", "Nouvel Ami"]);
  assert.equal(f.requests.length, 1);
  assert.equal(f.requests[0].name, "Inconnue Test");
  assert.equal(f.requests[0].username, "inconnue");
  assert.match(f.requests[0].avatar_url, /^https:\/\/images\.bitmoji\.com\/3d\/avatar\/859643639-99999_1-s5-v1\.webp/);
  assert.equal((await h.call("accept_friend", { user: "../x" })).error.code, "bad_request");
  assert.equal((await h.call("accept_friend", { user: f.requests[0].id })).ok, true);
  const f2 = (await h.call("friends", {})).result;
  assert.equal(f2.requests.length, 0);
  assert.equal((await h.call("dm", { user: "nope" })).error.code, "bad_request");
  const d = await h.call("dm", { user: AMI });
  assert.equal(d.result.conv, CONV, JSON.stringify(d));
  assert.equal(d.result.created, true);
  assert.equal((await h.call("dm", { user: AMI })).result.created, false, "known afterwards: no second call");
  assert.equal((await h.call("avatar", { url: "https://evil.example/x", dir: "/nonexistent", name: "a".repeat(16) })).error.code, "bad_request");
});

test("fake: a pushed friend request becomes an event", async (t) => {
  const h = runHelper(t, "demande_live");
  await h.wait((o) => o.ev === "hello");
  await h.call("login", { cookies: COOKIES, user_agent: UA });
  const ev = await h.wait((o) => o.ev === "friend_request");
  assert.equal(ev.item.name, "Inconnue Live");
});

test("fake: Snap's user search and a friend request, on demand", async (t) => {
  const h = runHelper(t, "ok");
  await h.wait((o) => o.ev === "hello");
  await h.call("login", { cookies: COOKIES, user_agent: UA });
  assert.equal((await h.call("search_users", { text: "ab" })).error.code, "bad_request");
  const r = await h.call("search_users", { text: "trouv" });
  assert.deepEqual(r.result.users.map((u) => u.username), ["trouvee", "nouvel"]);
  assert.equal((await h.call("add_friend", { user: "x" })).error.code, "bad_request");
  assert.equal((await h.call("add_friend", { user: "77777777-7777-4777-8777-777777777777" })).ok, true);
  assert.deepEqual((await h.call("friends", {})).result.sent, ["88888888-8888-4888-8888-888888888888"]);
});
