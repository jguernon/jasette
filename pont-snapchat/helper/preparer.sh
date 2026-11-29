#!/usr/bin/env bash
# Jasette — assembles the Snapchat helper (EXPERIMENTAL) into a directory
# ready to ship next to jasette-snapchat as `snapchat-helper/`:
#
#   <out>/index.mjs protocole.mjs normaliser.mjs faux.mjs package.json
#   <out>/node_modules/                 (npm ci from package-lock.json)
#   <out>/vendor/snapcap-native/dist/   (snapcap-native at the pinned commit, built with tsc)
#   <out>/vendor/snapcap-native/LICENSE (MIT notice, kept as is)
#   <out>/vendor/snapcap-native/vendor/snap-bundle/   only with --bundle
#
# Usage: preparer.sh [--out DIR] [--bundle]
#   --out     default: <repo>/.cache/snapchat/snapchat-helper
#   --bundle  also fetch Snap's web bundle snapshot (JS + WASM, Snap's code,
#             NOT MIT) from snapcap-native's GitHub release, sha256-checked.
#             Without it the helper answers "bundle_missing" at login.
#
# Network: github.com (snapcap sources, release asset) and registry.npmjs.org.
# Never snapchat.com. Everything big stays in <repo>/.cache/.
set -euo pipefail

ICI="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RACINE="$(cd "$ICI/../.." && pwd)"
CACHE="$RACINE/.cache/snapchat"
OUT="$CACHE/snapchat-helper"
BUNDLE=0
while [ $# -gt 0 ]; do
  case "$1" in
    --out) OUT="$2"; shift 2 ;;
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
SRC="$CACHE/snapcap-native-src"
if [ ! -d "$SRC/.git" ]; then
  git clone --quiet --no-checkout "$REPO" "$SRC"
fi
if ! git -C "$SRC" cat-file -e "$COMMIT^{commit}" 2>/dev/null; then
  git -C "$SRC" fetch --quiet origin
fi
git -C "$SRC" -c advice.detachedHead=false checkout --quiet --force "$COMMIT"
[ "$(git -C "$SRC" rev-parse HEAD)" = "$COMMIT" ] || { echo "commit snapcap inattendu" >&2; exit 1; }

rm -rf "$OUT.tmp"
mkdir -p "$OUT.tmp/vendor/snapcap-native"
cp "$ICI"/index.mjs "$ICI"/protocole.mjs "$ICI"/normaliser.mjs "$ICI"/faux.mjs \
   "$ICI"/package.json "$ICI"/package-lock.json "$OUT.tmp/"
cp "$ICI/LICENSE-snapcap-native" "$OUT.tmp/"
(cd "$OUT.tmp" && npm ci --cache "$RACINE/.cache/npm" --no-audit --no-fund --ignore-scripts >/dev/null)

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
(cd "$OUT.tmp" && npm prune --omit=dev --cache "$RACINE/.cache/npm" --no-audit --no-fund >/dev/null)

if [ "$BUNDLE" = 1 ]; then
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
echo "snapchat-helper prêt / ready : $OUT"
