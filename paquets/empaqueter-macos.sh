#!/usr/bin/env bash
# Jasette — the macOS package, built on the Mac from this Linux PC:
#   .cache/paquets/jasette-<version>-macos.dmg   Jasette.app to drag into Applications
#   .cache/paquets/version-macos.json            the in-app update (src/maj.rs):
#                                                versionCode, versionName, notes, and the
#                                                .dmg (URL, SHA-256, size)
#
#   paquets/empaqueter-macos.sh                 Apple Silicon (arm64)
#   paquets/empaqueter-macos.sh --universel     arm64 + x86_64 (Intel Macs too)
#   paquets/empaqueter-macos.sh --sans-signal   without the Signal bridge
#
# 1. rsync the sources to the Mac (~/Developer/jasette-macos/src, without .git,
#    .cache, android or signing);
# 2. ssh: macos/construire.sh (cargo, go, swiftc, iconutil, codesign, hdiutil);
# 3. the .dmg and version-macos.json come back into .cache/paquets/.
#
# Variables (passed on to the Mac):
#   JASETTE_MAC        the ssh host (default: macminitc)
#   JASETTE_IDENTITE   « Developer ID Application: Name (TEAM) »: real signature
#                      (otherwise ad hoc, for testing only)
#   JASETTE_NOTARY     notarytool profile in the Mac's keychain (e.g. jasette-notary):
#                      notarization and stapling of the .dmg
# The Mac needs Xcode; Rust (rustup) and Go are in ~/Developer/jasette-macos/outils
# (installed without sudo: see the header of macos/construire.sh).
set -euo pipefail
umask 022

ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
C="$PROJET/.cache"
# The main repo's .cache, even when run from a worktree (.cache/wt-macos).
DEPOT="$(dirname "$(git -C "$PROJET" rev-parse --path-format=absolute --git-common-dir)")"
SORTIE="${JASETTE_PAQUETS:-$DEPOT/.cache/paquets}"
MAC="${JASETTE_MAC:-macminitc}"
DISTANT="Developer/jasette-macos"
mkdir -p "$SORTIE"
cd "$PROJET"

VERSION="$(sed -n 's/^version = "\(.*\)"/\1/p' Cargo.toml | head -1)"
[[ -n "$VERSION" ]] || { echo "version introuvable dans Cargo.toml" >&2; exit 1; }
# The build number (build.rs): the number of commits, counted here (no .git on the Mac).
BUILD="$(git rev-list --count HEAD)"
echo "== Jasette $VERSION ($BUILD) pour macOS, sur $MAC"

echo "== rsync → $MAC:~/$DISTANT/src"
ssh "$MAC" "mkdir -p ~/$DISTANT/src"
rsync -a --delete \
	--exclude .git --exclude .claude --exclude .flatpak-builder --exclude node_modules --exclude sdk --exclude .cache --exclude target --exclude android --exclude signing \
	--exclude __pycache__ --exclude '*.tmp' --exclude session.json \
	./ "$MAC:$DISTANT/src/"

# Snapchat's Node helper (experimental; pure JavaScript, no Node on the Mac
# needed to build it): prepared here, next to the sources on the Mac.
echo "== snapchat-helper"
mkdir -p "$C/paquets-build"
"$PROJET/pont-snapchat/helper/preparer.sh" --out "$C/paquets-build/snapchat-helper-macos" > "$C/paquets-build/snapchat-helper-macos.log" 2>&1 \
	|| { cat "$C/paquets-build/snapchat-helper-macos.log" >&2; exit 1; }
[[ ! -e "$C/paquets-build/snapchat-helper-macos/vendor/snapcap-native/vendor" ]] || { echo "bundle de Snap dans le helper" >&2; exit 1; }
rsync -a --delete "$C/paquets-build/snapchat-helper-macos/" "$MAC:$DISTANT/snapchat-helper/"

q() { printf '%q' "$1"; }
ENV="JASETTE_BUILD_MACOS=$(q "$BUILD")"
[[ -n "${JASETTE_IDENTITE:-}" ]] && ENV+=" JASETTE_IDENTITE=$(q "$JASETTE_IDENTITE")"
[[ -n "${JASETTE_NOTARY:-}" ]] && ENV+=" JASETTE_NOTARY=$(q "$JASETTE_NOTARY")"
ARGS=""
for a in "$@"; do ARGS+=" $(q "$a")"; done

echo "== construction sur le Mac"
# caffeinate -i: the Mac does not go to sleep during the build.
ssh "$MAC" "cd ~/$DISTANT/src && env $ENV caffeinate -i bash macos/construire.sh$ARGS"

echo "== rapatriement"
DMG="jasette-$VERSION-macos.dmg"
rsync -a "$MAC:$DISTANT/sortie/$DMG" "$MAC:$DISTANT/sortie/version-macos.json" "$SORTIE/"
chmod 644 "$SORTIE/$DMG" "$SORTIE/version-macos.json"
(cd "$SORTIE" && sha256sum "$DMG")
ls -la "$SORTIE/$DMG" "$SORTIE/version-macos.json"
