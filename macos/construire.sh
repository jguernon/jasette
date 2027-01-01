#!/bin/bash
# Jasette for macOS — builds and packages, ON THE MAC (run by
# paquets/empaqueter-macos.sh from the Linux PC, or by hand):
#
#   macos/construire.sh               Apple Silicon (arm64) only
#   macos/construire.sh --universel   arm64 + x86_64 (« universal » binaries, lipo)
#   macos/construire.sh --sans-signal without the Signal bridge (libsignal takes long to compile)
#
# The working folder is the parent of the source copy:
#   ~/Developer/jasette-macos/
#     src/       the sources (rsync from the PC)
#     outils/    rustup + cargo (RUSTUP_HOME, CARGO_HOME), go, protoc, cmake
#     cache/     Go modules and caches, libsignal and its build
#     target/    Rust build (CARGO_TARGET_DIR)
#     sortie/    Jasette.app, the .dmg, version-macos.json
#
# Variables:
#   JASETTE_BUILD_MACOS   the number of commits (build.rs; given by the PC)
#   JASETTE_IDENTITE      a « Developer ID Application: … (TEAM) » identity from the
#                         keychain: signing with hardened runtime + timestamp.
#                         Without it: ad hoc signing (codesign -s -), for testing.
#   JASETTE_NOTARY        the name of a notarytool profile in the keychain (e.g.
#                         jasette-notary): the .dmg is then notarized and stapled.
#
# Preparing a Mac (once, no sudo, no Homebrew; Xcode installed):
#   D=~/Developer/jasette-macos; mkdir -p $D/outils && cd $D/outils
#   curl -sSf https://sh.rustup.rs -o rustup-init.sh
#   RUSTUP_HOME=$D/outils/rustup CARGO_HOME=$D/outils/cargo sh rustup-init.sh -y \
#       --no-modify-path --profile minimal -t x86_64-apple-darwin
#   curl -sSL https://go.dev/dl/go1.26.8.darwin-arm64.tar.gz | tar xz
# protoc and cmake (for libsignal) are downloaded by macos/libsignal.sh.
set -euo pipefail
export GOEXPERIMENT=jsonv2
umask 022

ICI="$(cd "$(dirname "$0")" && pwd)"
SRC="$(dirname "$ICI")"
BASE="$(dirname "$SRC")"
OUTILS="$BASE/outils"
C="$BASE/cache"
SORTIE="$BASE/sortie"
TRAVAIL="$SORTIE/travail"

UNIVERSEL=0
SIGNAL=1
for a in "$@"; do
	case "$a" in
		--universel) UNIVERSEL=1 ;;
		--sans-signal) SIGNAL=0 ;;
		*) echo "option inconnue : $a" >&2; exit 2 ;;
	esac
done

export RUSTUP_HOME="$OUTILS/rustup" CARGO_HOME="$OUTILS/cargo" CARGO_TARGET_DIR="$BASE/target"
export PATH="$OUTILS/cargo/bin:$OUTILS/go/bin:$OUTILS/cmake/CMake.app/Contents/bin:$OUTILS/protoc/bin:/usr/bin:/bin:/usr/sbin:/sbin"
export GOMODCACHE="$C/gomod" GOCACHE="$C/gocache" GOPATH="$C/gopath"
export GOTMPDIR="$C/gotmp" TMPDIR="$C/gotmp" GOFLAGS=-modcacherw GOTOOLCHAIN=local
export MACOSX_DEPLOYMENT_TARGET=12.0
# Go easy on the Mac (24 GB, 8 cores; it already went down under two builds
# with 8 jobs): 4 jobs at most, one build at a time. JASETTE_JOBS to change it.
JOBS="${JASETTE_JOBS:-4}"
export CARGO_BUILD_JOBS="$JOBS" GOMAXPROCS="$JOBS" CMAKE_BUILD_PARALLEL_LEVEL="$JOBS" NUM_JOBS="$JOBS"
mkdir -p "$C/gotmp" "$SORTIE" "$CARGO_TARGET_DIR"
# Spotlight does not index the build folders.
touch "$C/.metadata_never_index" "$CARGO_TARGET_DIR/.metadata_never_index" "$OUTILS/.metadata_never_index"

VERSION="$(sed -n 's/^version = "\(.*\)"/\1/p' "$SRC/Cargo.toml" | head -1)"
[[ -n "$VERSION" ]] || { echo "version introuvable dans Cargo.toml" >&2; exit 1; }
BUILD="${JASETTE_BUILD_MACOS:-0}"
echo "== Jasette $VERSION ($BUILD) pour macOS"

# The architectures: Rust (target), Go (GOARCH), clang (-arch).
RUST_CIBLES=(aarch64-apple-darwin)
GO_ARCHS=(arm64)
[[ $UNIVERSEL == 1 ]] && RUST_CIBLES+=(x86_64-apple-darwin) && GO_ARCHS+=(amd64)
rustup target add "${RUST_CIBLES[@]}" >/dev/null

rm -rf "$TRAVAIL"
mkdir -p "$TRAVAIL/bin"
BIN="$TRAVAIL/bin"

# One binary per architecture → a single one (lipo if there are several).
fusionner() {
	local sortie="$1"; shift
	if [[ $# == 1 ]]; then cp "$1" "$sortie"; else lipo -create "$@" -output "$sortie"; fi
	chmod 755 "$sortie"
}

# ---- 1. The desktop app (Rust + GPUI) ----
morceaux=()
for t in "${RUST_CIBLES[@]}"; do
	echo "== jasette ($t)"
	(cd "$SRC" && cargo build --release --target "$t")
	morceaux+=("$CARGO_TARGET_DIR/$t/release/jasette")
done
fusionner "$BIN/jasette" "${morceaux[@]}"
strip -x "$BIN/jasette" 2>/dev/null || true

# ---- 2. The bridges and the server (pure Go) ----
# jasette-serveur sits next to the bridges (it finds them there): « Je suis le
# serveur Jasette » runs it as a LaunchAgent (src/macos.rs), with iMessage
# (jasette-imessage, macOS only).
for paire in serveur:jasette-serveur pont-imessage:jasette-imessage pont:jasette-pont pont-meta:jasette-meta pont-ig:jasette-ig pont-threads:jasette-threads pont-wa:jasette-wa \
	pont-x:jasette-x pont-telegram:jasette-telegram pont-bluesky:jasette-bluesky pont-discord:jasette-discord \
	pont-reddit:jasette-reddit pont-tiktok:jasette-tiktok pont-linkedin:jasette-linkedin pont-slack:jasette-slack pont-groupme:jasette-groupme \
	pont-irc:jasette-irc pont-matrix:jasette-matrix:goolm pont-mastodon:jasette-mastodon pont-xmpp:jasette-xmpp \
	pont-zulip:jasette-zulip pont-snapchat:jasette-snapchat; do
	# dossier:nom[:tags] — Matrix needs the « goolm » tag (pure-Go olm, no libolm).
	IFS=: read -r dossier nom tags <<<"$paire"
	morceaux=()
	for g in "${GO_ARCHS[@]}"; do
		echo "== $nom ($g)"
		(cd "$SRC/$dossier" && CGO_ENABLED=0 GOOS=darwin GOARCH="$g" GOTOOLCHAIN=auto go build -p "$JOBS" -trimpath ${tags:+-tags "$tags"} -ldflags "-s -w" -o "$BIN/$nom-$g" .)
		morceaux+=("$BIN/$nom-$g")
	done
	fusionner "$BIN/$nom" "${morceaux[@]}"
	rm -f "${morceaux[@]}"
done

# ---- 3. Signal: libsignal-ffi (Rust, static) then cgo ----
if [[ $SIGNAL == 1 ]]; then
	if bash "$ICI/libsignal.sh" "${RUST_CIBLES[@]}"; then
		morceaux=()
		for t in "${RUST_CIBLES[@]}"; do
			case "$t" in aarch64-*) g=arm64; a=arm64 ;; *) g=amd64; a=x86_64 ;; esac
			echo "== jasette-signal ($g)"
			(cd "$SRC/pont-signal" && CGO_ENABLED=1 GOOS=darwin GOARCH="$g" CC="clang -arch $a" CXX="clang++ -arch $a" \
				CGO_LDFLAGS="-L$C/libsignal-target/$t/release" \
				go build -p "$JOBS" -trimpath -ldflags "-s -w" -o "$BIN/jasette-signal-$g" .)
			morceaux+=("$BIN/jasette-signal-$g")
		done
		fusionner "$BIN/jasette-signal" "${morceaux[@]}"
		rm -f "${morceaux[@]}"
	else
		echo "Échec de compilation de libsignal" >&2
		exit 1
	fi
fi

# ---- 4. The login windows (Swift, WKWebView) ----
morceaux=()
for t in "${RUST_CIBLES[@]}"; do
	case "$t" in aarch64-*) a=arm64 ;; *) a=x86_64 ;; esac
	echo "== jasette-connexion ($a)"
	xcrun swiftc -O -target "$a-apple-macos12.0" "$ICI/connexion/main.swift" -o "$BIN/jasette-connexion-$a" \
		-module-cache-path "$C/swift-modules"
	morceaux+=("$BIN/jasette-connexion-$a")
done
fusionner "$BIN/jasette-connexion" "${morceaux[@]}"
rm -f "${morceaux[@]}"

# ---- 5. Jasette.app ----
echo "== Jasette.app"
APP="$TRAVAIL/Jasette.app"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
for f in "$BIN"/*; do install -m755 "$f" "$APP/Contents/MacOS/"; done
sed -e "s/@VERSION@/$VERSION/g" -e "s/@BUILD@/$BUILD/g" "$ICI/Info.plist" > "$APP/Contents/Info.plist"
plutil -lint "$APP/Contents/Info.plist" >/dev/null
printf 'APPL????' > "$APP/Contents/PkgInfo"
cp "$SRC/LICENSE" "$APP/Contents/Resources/LICENSE.txt"
# Snapchat (experimental): its Node helper, prepared on the PC
# (paquets/empaqueter-macos.sh → $BASE/snapchat-helper; pure JavaScript, never
# Snap's web bundle). In Resources: only code belongs in Contents/MacOS; the
# bridge looks in ../Resources/snapchat-helper. Node.js is not shipped: the
# bridge finds nodejs.org's /usr/local/bin/node or Homebrew's.
if [[ -f "$BASE/snapchat-helper/index.mjs" ]]; then
	rm -rf "$APP/Contents/Resources/snapchat-helper"
	cp -R "$BASE/snapchat-helper" "$APP/Contents/Resources/snapchat-helper"
else
	echo "!! snapchat-helper absent ($BASE/snapchat-helper) : Jasette.app sans Snapchat" >&2
	rm -f "$BIN/jasette-snapchat" "$APP/Contents/MacOS/jasette-snapchat"
fi

# The icon: an .iconset from the PNGs in assets/png, then iconutil.
ICONES="$TRAVAIL/jasette.iconset"
mkdir -p "$ICONES"
P="$SRC/assets/png"
cp "$P/jasette-16.png" "$ICONES/icon_16x16.png"
cp "$P/jasette-32.png" "$ICONES/icon_16x16@2x.png"
cp "$P/jasette-32.png" "$ICONES/icon_32x32.png"
cp "$P/jasette-64.png" "$ICONES/icon_32x32@2x.png"
cp "$P/jasette-128.png" "$ICONES/icon_128x128.png"
cp "$P/jasette-256.png" "$ICONES/icon_128x128@2x.png"
cp "$P/jasette-256.png" "$ICONES/icon_256x256.png"
cp "$P/jasette-512.png" "$ICONES/icon_256x256@2x.png"
cp "$P/jasette-512.png" "$ICONES/icon_512x512.png"
sips -z 1024 1024 "$P/jasette-512.png" --out "$ICONES/icon_512x512@2x.png" >/dev/null
iconutil -c icns "$ICONES" -o "$APP/Contents/Resources/jasette.icns"

# ---- 6. Signing ----
# Each executable first, then the bundle (no --deep for the real signature).
if [[ -n "${JASETTE_IDENTITE:-}" ]]; then
	echo "== signature : $JASETTE_IDENTITE"
	SIGNE=(codesign --force --timestamp --options runtime --entitlements "$ICI/jasette.entitlements" -s "$JASETTE_IDENTITE")
else
	echo "== signature ad hoc (essais seulement : Gatekeeper refusera l'app téléchargée)"
	SIGNE=(codesign --force --options runtime --entitlements "$ICI/jasette.entitlements" -s -)
fi
for f in "$APP/Contents/MacOS"/*; do
	[[ "$(basename "$f")" == jasette ]] && continue
	"${SIGNE[@]}" "$f"
done
"${SIGNE[@]}" "$APP/Contents/MacOS/jasette"
"${SIGNE[@]}" "$APP"
codesign --verify --strict --verbose=1 "$APP"

# ---- 7. The .dmg (drag Jasette into Applications) ----
ARCH_NOM="arm64"
[[ $UNIVERSEL == 1 ]] && ARCH_NOM="universel"
DMG="$SORTIE/jasette-$VERSION-macos.dmg"
echo "== $(basename "$DMG") ($ARCH_NOM)"
SCENE="$TRAVAIL/dmg"
mkdir -p "$SCENE"
cp -R "$APP" "$SCENE/"
ln -s /Applications "$SCENE/Applications"
rm -f "$DMG"
hdiutil create -quiet -volname "Jasette" -srcfolder "$SCENE" -fs HFS+ -format UDZO -imagekey zlib-level=9 -ov "$DMG"
if [[ -n "${JASETTE_IDENTITE:-}" ]]; then
	codesign --force --timestamp -s "$JASETTE_IDENTITE" "$DMG"
fi
if [[ -n "${JASETTE_NOTARY:-}" ]]; then
	[[ -n "${JASETTE_IDENTITE:-}" ]] || { echo "JASETTE_NOTARY demande JASETTE_IDENTITE (Developer ID)" >&2; exit 1; }
	echo "== notarisation (profil $JASETTE_NOTARY)"
	xcrun notarytool submit "$DMG" --keychain-profile "$JASETTE_NOTARY" --wait
	xcrun stapler staple "$DMG"
	xcrun stapler validate "$DMG"
fi
# Also keep the app outside the .dmg (testing on this Mac).
rm -rf "$SORTIE/Jasette.app"
cp -R "$APP" "$SORTIE/"

# ---- 8. version-macos.json (the in-app update, src/maj.rs) ----
# Like version-linux.json (paquets/empaqueter.sh): the number comes from the binary
# (« jasette 1.0.1 (123) 10123 »), the package is the .dmg (key « dmg »).
LIGNE="$("$APP/Contents/MacOS/jasette" --version)"
CODE="${LIGNE##* }"
NOM="$(sed 's/^jasette //; s/ [0-9]*$//' <<<"$LIGNE")"
[[ "$CODE" =~ ^[0-9]+$ && -n "$NOM" ]] || { echo "jasette --version illisible : $LIGNE" >&2; exit 1; }
/usr/bin/python3 -I - "$SORTIE/version-macos.json" "$CODE" "$NOM" "$SRC/paquets/notes-maj.json" \
	"https://jonathanguernon.net/jasette/telecharger/$(basename "$DMG")?v=$CODE" "$DMG" "$ARCH_NOM" <<'PY'
import hashlib, json, os, sys
sortie, code, nom, notes, url, dmg, arch = sys.argv[1:]
n = {"fr": "", "en": ""}
if os.path.isfile(notes):
    with open(notes, encoding="utf-8") as f:
        lu = json.load(f)
    n = {"fr": str(lu.get("fr", "")).strip(), "en": str(lu.get("en", "")).strip()}
h = hashlib.sha256()
with open(dmg, "rb") as f:
    for bloc in iter(lambda: f.read(1 << 20), b""):
        h.update(bloc)
v = {"versionCode": int(code), "versionName": nom, "notes": n,
     "dmg": {"url": url, "sha256": h.hexdigest(), "taille": os.path.getsize(dmg), "architecture": arch}}
with open(sortie + ".tmp", "w", encoding="utf-8") as f:
    json.dump(v, f, ensure_ascii=False, indent=2)
    f.write("\n")
os.replace(sortie + ".tmp", sortie)
PY
chmod 644 "$SORTIE/version-macos.json"
rm -rf "$TRAVAIL"
echo "== fini"
ls -la "$DMG" "$SORTIE/version-macos.json"
