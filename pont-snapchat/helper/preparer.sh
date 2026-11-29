#!/usr/bin/env bash
# Jasette — assembles the Snapchat helper (EXPERIMENTAL) into a directory
# ready to ship next to jasette-snapchat as `snapchat-helper/`:
#
#   <out>/*.mjs (index, protocole, normaliser, media, amis, faux) package.json
#   <out>/node_modules/                 (npm ci from package-lock.json)
#   <out>/vendor/snapcap-native/dist/   (snapcap-native at the pinned commit, built with tsc)
#   <out>/vendor/snapcap-native/LICENSE (MIT notice, kept as is)
#
# Snap's web bundle (JS + WASM, Snap's code, NOT MIT) is NOT part of it: the
# bridge downloads it from Snap's own servers on the user's machine at the
# first login (bundle.go) and passes it to the helper (--bundle).
#
# Usage: preparer.sh [--out DIR] [--src DIR] [--bundle]
#   --out     default: <repo>/.cache/snapchat/snapchat-helper
#   --src     an existing snapcap-native source tree at the pinned commit (offline
#             builds: Flatpak); no git, no network for it. npm's cache: npm_config_cache
#             if set (with npm_config_offline=true: no network at all), else .cache/npm.
#   --bundle  DEVELOPMENT ONLY, never for packages: also put snapcap's own
#             snapshot of the bundle (GitHub release, sha256-checked) in
#             vendor/snapcap-native/vendor/snap-bundle, for running the
#             helper by hand without the bridge.
#
# Network: github.com (snapcap sources; --bundle: release asset) and
# registry.npmjs.org. Never snapchat.com. Everything big stays in .cache/.
set -euo pipefail

ICI="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RACINE="$(cd "$ICI/../.." && pwd)"
CACHE="$RACINE/.cache/snapchat"
OUT="$CACHE/snapchat-helper"
BUNDLE=0
SRC=""
while [ $# -gt 0 ]; do
  case "$1" in
    --out) OUT="$2"; shift 2 ;;
    --src) SRC="$(cd "$2" && pwd)"; shift 2 ;;
    --bundle) BUNDLE=1; shift ;;
    *) echo "preparer.sh : option inconnue $1" >&2; exit 2 ;;
  esac
done

command -v node >/dev/null || { echo "Node.js manquant / missing (>= 22)" >&2; exit 1; }
MAJ="$(node -p 'process.versions.node.split(".")[0]')"
[ "$MAJ" -ge 22 ] || { echo "Node.js >= 22 requis / required (trouvé $MAJ)" >&2; exit 1; }

lire() { node -p "require('$ICI/package.json').snapcap.$1"; }
REPO="$(lire repo)"
COMMIT="$(lire commit)"
TAG="$(lire bundle.release_tag)"
ASSET="$(lire bundle.asset)"
SHA="$(lire bundle.sha256)"

mkdir -p "$CACHE"
NPM_CACHE="${npm_config_cache:-$RACINE/.cache/npm}"
if [ -z "$SRC" ]; then
  SRC="$CACHE/snapcap-native-src"
  if [ ! -d "$SRC/.git" ]; then
    git clone --quiet --no-checkout "$REPO" "$SRC"
  fi
  if ! git -C "$SRC" cat-file -e "$COMMIT^{commit}" 2>/dev/null; then
    git -C "$SRC" fetch --quiet origin
  fi
  git -C "$SRC" -c advice.detachedHead=false checkout --quiet --force "$COMMIT"
  [ "$(git -C "$SRC" rev-parse HEAD)" = "$COMMIT" ] || { echo "commit snapcap inattendu" >&2; exit 1; }
fi
[ -f "$SRC/tsconfig.build.json" ] && [ -d "$SRC/src" ] || { echo "sources snapcap incomplètes : $SRC" >&2; exit 1; }

rm -rf "$OUT.tmp"
mkdir -p "$OUT.tmp/vendor/snapcap-native"
# every module next to index.mjs (amis.mjs was once forgotten here)
cp "$ICI"/*.mjs \
   "$ICI"/package.json "$ICI"/package-lock.json "$OUT.tmp/"
cp "$ICI/LICENSE-snapcap-native" "$OUT.tmp/"
(cd "$OUT.tmp" && npm ci --cache "$NPM_CACHE" --no-audit --no-fund --ignore-scripts >/dev/null)

# Snap's bundle lives in the user's data folder (downloaded from Snap by the
# bridge), not inside snapcap: make every place snapcap computes
# vendor/snap-bundle read SNAPCAP_BUNDLE_DIR first.
node - "$SRC/src" <<'JS'
const fs = require("fs"), path = require("path");
const root = process.argv[2];
const re = /join\(\s*import\.meta\.dirname,[^;]*?"snap-bundle",?\s*\)/gs;
let n = 0;
(function walk(d) {
  for (const e of fs.readdirSync(d, { withFileTypes: true })) {
    const p = path.join(d, e.name);
    if (e.isDirectory()) walk(p);
    else if (p.endsWith(".ts") && !p.endsWith(".test.ts")) {
      const s = fs.readFileSync(p, "utf8");
      const t = s.replace(re, (m) => { n++; return `(process.env.SNAPCAP_BUNDLE_DIR || ${m})`; });
      if (t !== s) fs.writeFileSync(p, t);
    }
  }
})(root);
if (n !== 5) { console.error(`patch SNAPCAP_BUNDLE_DIR : ${n} sites au lieu de 5`); process.exit(1); }
JS

# Jasette's fixes to snapcap (exact replacements; the build stops if
# upstream changed the spot):
#  1. chat-wasm-boot: the main realm's chat WASM never boots with Snap's
#     current bundle (Snap starts it from its web worker, which snapcap does
#     not run; messaging uses its own "standalone" realm). snapcap treats it
#     as non-fatal but waited 30 s for nothing at every start: 3 s.
#  2. mint-from-cookies: only a refused SSO (no ticket, not 429/5xx) means
#     "cookie no longer valid"; a network error or Snap being down no longer
#     falls through to the (refused) password login, which the bridge would
#     take for an expired session and wipe it.
#  3. ws-shim: a short diagnostic of the live-push (duplex) handshake: cookie
#     NAMES only, the bearer's length and shape (never a value), and on a
#     refused handshake its status, a few response headers and 300 bytes of
#     body; the status is kept for the helper (globalThis.__jasetteDuplex).
#  4. ws-shim + setup: the handshake as a browser sends it
#     ("Sec-WebSocket-Protocol: snap-ws-auth, <token>" with ", " like Chrome
#     and Firefox, where the ws package writes ","; Cache-Control/Pragma
#     no-cache), a token getter the helper can update
#     (globalThis.__jasetteDuplexBearer), and after a refused handshake a
#     one-shot hook (globalThis.__jasetteDuplexRetry) that reports the socket
#     closed so Snap's own duplex client reconnects once, 3 s later.
#  6. grpc-web-factory: the messaging realm's gRPC took the bearer of its
#     start for its whole life (Snap answered 401 after ~1 h); it now reads
#     the helper's renewed one (globalThis.__jasetteDuplexBearer) first.
#  5. messaging manager: _jasetteBundle() hands the helper the bundle's
#     messaging session and realm (private in snapcap), to resolve a
#     friend's 1:1 conversation the way Snap's web client does (module 56639:
#     fetchConversationByParticipants, then createConversation if none).
node - "$SRC/src" <<'JS'
const fs = require("fs"), path = require("path");
const root = process.argv[2];
function patch(rel, pairs) {
  const p = path.join(root, rel);
  let s = fs.readFileSync(p, "utf8");
  for (const [a, b] of pairs) {
    if (s.split(a).length !== 2) { console.error(`patch ${rel} : motif introuvable / pattern not found: ${a.slice(0, 60)}`); process.exit(1); }
    s = s.replace(a, () => b);
  }
  fs.writeFileSync(p, s);
}
patch("bundle/chat-wasm-boot.ts", [
  ["Date.now() - startedAt > 30_000", "Date.now() - startedAt > 3_000"],
  ["chat WASM init timed out (>30s)", "main-realm chat WASM not started (>3s, expected with Snap's current bundle; messaging uses its own realm)"],
]);
patch("api/auth/mint-from-cookies.ts", [
  ["  } catch {\n    return false;\n  }", "  } catch (e) {\n    const m = String((e as Error)?.message ?? e);\n    if (/couldn't extract bearer/.test(m) && !/status=(429|5\\d\\d)/.test(m)) return false;\n    throw e;\n  }"],
]);
patch("bundle/chat/standalone/session/setup.ts", [
  ["En.setAuthTokenGetter(() => Promise.resolve(opts.bearer));",
   "En.setAuthTokenGetter(() => Promise.resolve((globalThis as Record<string, unknown>).__jasetteDuplexBearer as string || opts.bearer));"],
]);
patch("bundle/chat/standalone/session/ws-shim.ts", [
  [
    "this.inner = new NodeWS(url, protocols, {\n",
    "this.inner = new NodeWS(url, protocols, {\n" +
    "        finishRequest: (req: import(\"node:http\").ClientRequest) => {\n" +
    "          if (Array.isArray(protocols) && protocols.length > 1) req.setHeader(\"Sec-WebSocket-Protocol\", protocols.join(\", \"));\n" +
    "          req.setHeader(\"Cache-Control\", \"no-cache\");\n" +
    "          req.setHeader(\"Pragma\", \"no-cache\");\n" +
    "          req.end();\n" +
    "        },\n",
  ],
  [
    "log(`[ws.shim] OPEN url=${url}`);",
    "log(`[ws.shim] OPEN url=${url}`);\n" +
    "        (globalThis as Record<string, unknown>).__jasetteDuplex = { status: 101, open: true, at: Date.now() };",
  ],
  [
    "log(`[ws.shim] CTOR url=${url}\\n  ${stack}`);",
    "void stack;\n" +
    "      {\n" +
    "        const names = (preboundCookies || \"\").split(/;\\s*/).map((c) => c.split(\"=\")[0]).filter(Boolean);\n" +
    "        const ps = Array.isArray(protocols) ? protocols : protocols ? [protocols] : [];\n" +
    "        const tok = String(ps[1] ?? \"\");\n" +
    "        const need = [\"sc-a-nonce\", \"_scid\", \"sc_at\"].filter((n) => !names.includes(n));\n" +
    "        log(`[ws.shim] duplex url=${url} cookies=[${names.join(\",\")}]${need.length ? \" MISSING=\" + need.join(\",\") : \"\"} protocols=${ps.length} token.len=${tok.length} token.dots=${tok.split(\".\").length - 1}`);\n" +
    "      }",
  ],
  [
    "log(`[ws.shim] UNEXPECTED-RESPONSE ${res.statusCode} ${res.statusMessage}`);",
    "log(`[ws.shim] UNEXPECTED-RESPONSE ${res.statusCode} ${res.statusMessage}`);\n" +
    "        try {\n" +
    "          const g = globalThis as Record<string, unknown>;\n" +
    "          const prev = g.__jasetteDuplex as { n?: number } | undefined;\n" +
    "          g.__jasetteDuplex = { status: res.statusCode, at: Date.now(), n: (prev?.n ?? 0) + 1 };\n" +
    "          let fired = false;\n" +
    "          g.__jasetteDuplexRetry = () => {\n" +
    "            if (fired) return false;\n" +
    "            fired = true;\n" +
    "            this.readyState = 3;\n" +
    "            const ce = { type: \"close\", code: 1006, reason: \"\", wasClean: false, target: this };\n" +
    "            this.onclose?.(ce);\n" +
    "            this.fireListeners(\"close\", ce);\n" +
    "            return true;\n" +
    "          };\n" +
    "          const h = (res.headers || {}) as Record<string, unknown>;\n" +
    "          const keep = Object.keys(h).filter((k) => /^(www-authenticate|content-type|server|grpc-status|grpc-message|x-snap[\\w-]*|x-envoy[\\w-]*|x-request-id)$/i.test(k));\n" +
    "          log(`[ws.shim] refus/refused headers: ${keep.map((k) => `${k}=${String(h[k]).slice(0, 160)}`).join(\" | \") || \"(none)\"}`);\n" +
    "          let body = \"\";\n" +
    "          res.on(\"data\", (d: Buffer) => { if (body.length < 300) body += d.toString(\"utf8\"); });\n" +
    "          res.on(\"end\", () => log(`[ws.shim] refus/refused body: ${JSON.stringify(body.slice(0, 300))}`));\n" +
    "        } catch { /* diagnostic only */ }",
  ],
]);
patch("bundle/chat/standalone/session/grpc-web-factory.ts", [
  ["authorization: `Bearer ${bearer}`,",
   "authorization: `Bearer ${(globalThis as Record<string, unknown>).__jasetteDuplexBearer as string || bearer}`,"],
]);
patch("api/messaging/manager.ts", [
  ["  setTyping(convId: string, durationMs: number): Promise<void> {",
   "  async _jasetteBundle(): Promise<{ session: unknown; realm: unknown }> {\n" +
   "    await this.#internal.ensureSession();\n" +
   "    return { session: this.#internal.session.get(), realm: this.#internal.realm.get() };\n" +
   "  }\n\n" +
   "  setTyping(convId: string, durationMs: number): Promise<void> {"],
]);
JS

# Build snapcap with our pinned TypeScript; type-checking is upstream's job
# (their tsconfig wants @types/bun), we only need the emitted JavaScript.
cat > "$CACHE/tsconfig.jasette.json" <<EOF
{
  "extends": "$SRC/tsconfig.build.json",
  "compilerOptions": {
    "types": [],
    "noCheck": true,
    "declaration": false,
    "declarationMap": false,
    "sourceMap": false,
    "rootDir": "$SRC/src",
    "outDir": "$OUT.tmp/vendor/snapcap-native/dist"
  },
  "include": ["$SRC/src/**/*"],
  "exclude": ["$SRC/src/**/*.test.ts"]
}
EOF
"$OUT.tmp/node_modules/.bin/tsc" -p "$CACHE/tsconfig.jasette.json"
cp "$SRC/LICENSE" "$SRC/package.json" "$OUT.tmp/vendor/snapcap-native/"
printf '%s\n' "$COMMIT" > "$OUT.tmp/vendor/snapcap-native/COMMIT"
# The compiler is only needed here.
(cd "$OUT.tmp" && npm prune --omit=dev --cache "$NPM_CACHE" --no-audit --no-fund >/dev/null)

if [ "$BUNDLE" = 1 ]; then
  echo "preparer.sh --bundle : copie de DÉVELOPPEMENT, à ne jamais empaqueter / DEVELOPMENT copy, never package it" >&2
  TGZ="$CACHE/$TAG-$ASSET"
  if [ ! -f "$TGZ" ] || [ "$(sha256sum "$TGZ" | cut -d' ' -f1)" != "$SHA" ]; then
    curl -fsSL -o "$TGZ.part" "https://github.com/codingbutter/snapcap-native/releases/download/$TAG/$ASSET"
    mv "$TGZ.part" "$TGZ"
  fi
  [ "$(sha256sum "$TGZ" | cut -d' ' -f1)" = "$SHA" ] || { echo "sha256 du bundle incorrect" >&2; exit 1; }
  # The archive holds snap-bundle/ (upstream extracts it into vendor/).
  mkdir -p "$OUT.tmp/vendor/snapcap-native/vendor"
  tar -xzf "$TGZ" -C "$OUT.tmp/vendor/snapcap-native/vendor" --no-same-owner
  [ -d "$OUT.tmp/vendor/snapcap-native/vendor/snap-bundle" ] || { echo "bundle : snap-bundle/ absent de l'archive" >&2; exit 1; }
fi

rm -rf "$OUT"
mv "$OUT.tmp" "$OUT"
# No symlinks (npm .bin shims): the in-app updaters refuse them in archives.
rm -rf "$OUT/node_modules/.bin"
if find "$OUT" -type l | grep -q .; then echo "liens symboliques dans $OUT" >&2; exit 1; fi

echo "snapchat-helper prêt / ready : $OUT"
