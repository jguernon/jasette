#!/usr/bin/env bash
# Jasette — assembles the Snapchat helper (EXPERIMENTAL) into a directory
# ready to ship next to jasette-snapchat as `snapchat-helper/`:
#
#   <out>/index.mjs protocole.mjs normaliser.mjs faux.mjs package.json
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
cp "$ICI"/index.mjs "$ICI"/protocole.mjs "$ICI"/normaliser.mjs "$ICI"/faux.mjs \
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
