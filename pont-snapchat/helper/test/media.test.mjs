// Synthetic Snap media fixtures built from the send-side layout
// (snapcap _media_send.ts) and Snap's web bundle protobufs.
import test from "node:test";
import assert from "node:assert/strict";
import { createCipheriv, randomBytes } from "node:crypto";
import { deflateRawSync } from "node:zlib";
import { BOLT_RESOLVE, b64url, mediaHost, mediaOf, openMedia, parseRef, scan, sniff, unzipMedia } from "../media.mjs";
import { normaliseMessage } from "../normaliser.mjs";

// ---- a tiny protobuf writer ----
const vint = (n) => {
  const out = [];
  let v = BigInt(n);
  do {
    let b = Number(v & 0x7fn);
    v >>= 7n;
    if (v) b |= 0x80;
    out.push(b);
  } while (v);
  return out;
};
const ld = (f, bytes) => [...vint((f << 3) | 2), ...vint(bytes.length), ...bytes];
const vf = (f, n) => [...vint(f << 3), ...vint(n)];
const str = (s) => [...Buffer.from(s, "utf8")];
const msg = (...parts) => parts.flat();
const u8 = (a) => new Uint8Array(a);

const JPEG = u8([0xff, 0xd8, 0xff, 0xe0, 0, 16, 0x4a, 0x46, 0x49, 0x46, 0, 1, ...randomBytes(300), 0xff, 0xd9]);
const key = randomBytes(32);
const iv = randomBytes(16);
const enc = (b) => {
  const c = createCipheriv("aes-256-cbc", key, iv);
  return u8(Buffer.concat([c.update(b), c.final()]));
};

// Decrypted content of a chat photo (send-side shape): key twice.
const d2 = msg(
  ld(5, msg(vf(1, 640), vf(2, 480))),
  ld(4, msg(ld(1, str(key.toString("base64") + "\n")), ld(2, str(iv.toString("base64"))))),
  ld(19, msg(ld(1, [...key]), ld(2, [...iv]))),
  vf(20, 3),
);
const wrapper = msg(vf(8, 2), ld(4, vf(6, 1)), ld(5, ld(1, ld(1, d2))));
const content = u8(ld(3, ld(3, wrapper)));
// The envelope's MessageContent: contentType 3, mediaReferenceLists.
const co = u8(msg(ld(1, str("token-abc")), ld(2, msg(ld(2, str("media-base-xyz"))))));
const overlayCo = u8(msg(ld(1, str("overlay-token"))));
const envelope = u8(msg(vf(2, 3), ld(4, [1, 2, 3]), ld(5, msg(ld(1, msg(ld(3, [...co]), vf(8, 2), vf(6, 1))), ld(1, msg(ld(3, [...overlayCo]), vf(8, 1)))))));

test("scan: the key pair from a chat photo's content (base64 and raw)", () => {
  const { keys, refs } = scan(content);
  assert.equal(refs.length, 0);
  assert.deepEqual(keys, [[key.toString("base64"), iv.toString("base64")]]);
});

test("scan: the content object from the envelope, overlay skipped", () => {
  const { refs } = scan(envelope);
  assert.equal(refs.length, 1);
  assert.deepEqual(Buffer.from(refs[0].co, "base64"), Buffer.from(co));
  assert.equal(refs[0].type, 2);
  assert.equal(BOLT_RESOLVE + b64url(co), "https://web.snapchat.com/bolt-http/resolve?co=" + Buffer.from(co).toString("base64url"));
});

test("openMedia: AES-256-CBC round trip → JPEG", () => {
  const m = openMedia(enc(JPEG), [[randomBytes(32).toString("base64"), iv.toString("base64")], [key.toString("base64"), iv.toString("base64")]]);
  assert.equal(m.mime, "image/jpeg");
  assert.deepEqual(Buffer.from(m.bytes), Buffer.from(JPEG));
  assert.equal(openMedia(enc(JPEG), []), undefined);
  assert.equal(openMedia(JPEG, []).mime, "image/jpeg"); // clear copy
});

function zip(entries) {
  const parts = [];
  for (const [name, data, deflate] of entries) {
    const body = deflate ? deflateRawSync(data) : Buffer.from(data);
    const h = Buffer.alloc(30);
    h.writeUInt32LE(0x04034b50, 0);
    h.writeUInt16LE(deflate ? 8 : 0, 8);
    h.writeUInt32LE(body.length, 18);
    h.writeUInt32LE(data.length, 22);
    h.writeUInt16LE(Buffer.byteLength(name), 26);
    parts.push(h, Buffer.from(name), body);
  }
  return u8(Buffer.concat(parts));
}

test("openMedia: a snap zip (media~ + overlay~) → the media", () => {
  const z = zip([["overlay~1", u8([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 1, 2]), false], ["media~2", JPEG, true]]);
  assert.equal(sniff(z), "application/zip");
  assert.deepEqual(Buffer.from(unzipMedia(z)), Buffer.from(JPEG));
  const m = openMedia(enc(z), [[key.toString("base64"), iv.toString("base64")]]);
  assert.equal(m.mime, "image/jpeg");
});

test("mediaOf / normaliseMessage: an EXTERNAL_MEDIA message → one image attachment ref", () => {
  const raw = { conversationId: "c1", messageCreationTimestamp: 1795000000000n };
  const item = normaliseMessage({ content, contentType: 3, isSender: false, raw });
  assert.equal(item.kind, "media");
  assert.equal(item.media.length, 1);
  assert.equal(item.media[0].kind, "image");
  const r = parseRef(item.media[0].ref);
  assert.equal(r.c, "c1");
  assert.equal(r.t, 1795000000000);
  assert.equal(r.r, undefined); // resolved from the envelope at download time
  assert.deepEqual(r.k, [[key.toString("base64"), iv.toString("base64")]]);
  // A content object in the raw record (Embind) is used directly.
  const withRef = mediaOf({ content, contentType: 3, raw: { x: { mediaReferences: [{ contentObject: co, mediaType: 3 }] } } }, 1, "c1");
  assert.equal(withRef[0].kind, "video");
  assert.ok(parseRef(withRef[0].ref).r.co);
  // A photo sent from the phone arrives as a snap (contentType 1): offered too.
  assert.equal(normaliseMessage({ content, contentType: 1, raw }).media.length, 1);
  // A status (contentType 7) is not media.
  const st = normaliseMessage({ content: new Uint8Array([0x42, 3, 0x8a, 1, 0]), contentType: 7, raw });
  assert.equal(st.media, undefined);
  assert.equal(st.kind, "status");
});

test("mediaHost: Snap's resolver and CDNs only", () => {
  assert.ok(mediaHost("https://web.snapchat.com/bolt-http/resolve?co=x"));
  assert.ok(mediaHost("https://cf-st.sc-cdn.net/x"));
  assert.ok(mediaHost("https://bolt-gcdn.sc-cdn.net/x"));
  assert.ok(!mediaHost("http://cf-st.sc-cdn.net/x"));
  assert.ok(!mediaHost("https://evil.example/x"));
});
