#!/usr/bin/env bash
# Regenerates the offline sources of the Flatpak manifest (Flathub builds
# without network access):
#   flatpak/cargo-sources.json            crates of Jasette's Cargo.lock
#   flatpak/libsignal-cargo-sources.json  crates of libsignal's Cargo.lock (the tag
#                                         mautrix-signal requires, see pont-signal/build.sh)
#   flatpak/go/<bridge>/sources.json      Go modules of each bridge (proxy.golang.org zips)
#   flatpak/go/<bridge>/modules.txt       the matching vendor/modules.txt
#   flatpak/node/snapchat-helper-sources.json  npm packages of pont-snapchat/helper's
#                                         package-lock.json (flatpak-node-generator)
#
# Run it after any change to Cargo.lock, a go.mod/go.sum, pont-snapchat/helper/package-lock.json,
# or the libsignal version.
# It prints the libsignal tag and commit to put in net.jasette.Jasette.yml.
#
# Tools (fetched once into .cache/, never ~/.cache or /tmp):
#   .cache/flatpak-builder-tools   https://github.com/flatpak/flatpak-builder-tools
#   .cache/fpvenv                  Python venv with aiohttp, tomlkit, pyyaml
#   .cache/gopath/bin/flatpak-go-mod   https://github.com/dennwc/flatpak-go-mod
set -euo pipefail
export GOEXPERIMENT=jsonv2

ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
C="$PROJET/.cache"
export GOMODCACHE="$C/gomod" GOCACHE="$C/gocache" GOPATH="$C/gopath"
export GOTMPDIR="$C/gotmp" TMPDIR="$C/gotmp" GOFLAGS=-modcacherw GOTOOLCHAIN=local
mkdir -p "$C/gotmp" "$C/flatpak-gen"

# ---- The tools ----
if [[ ! -d "$C/flatpak-builder-tools/.git" ]]; then
	git clone -q --depth 1 https://github.com/flatpak/flatpak-builder-tools.git "$C/flatpak-builder-tools"
fi
if [[ ! -x "$C/fpvenv/bin/python" ]]; then
	python3 -m venv "$C/fpvenv"
	"$C/fpvenv/bin/pip" -q install aiohttp tomlkit pyyaml
fi
if [[ ! -x "$C/gopath/bin/flatpak-go-mod" ]]; then
	go install github.com/dennwc/flatpak-go-mod@latest
fi
CARGO_GEN=("$C/fpvenv/bin/python" "$C/flatpak-builder-tools/cargo/flatpak-cargo-generator.py")

# ---- Jasette (Rust) ----
echo "== cargo-sources.json"
"${CARGO_GEN[@]}" "$PROJET/Cargo.lock" -o "$ICI/cargo-sources.json"

# ---- libsignal (Rust, for the Signal bridge) ----
(cd "$PROJET/pont-signal" && go mod download go.mau.fi/mautrix-signal)
SIGNAL_MOD="$(cd "$PROJET/pont-signal" && go list -m -f '{{.Dir}}' go.mau.fi/mautrix-signal)"
VERSION="$(sed -n 's/^const Version = "\(.*\)"/\1/p' "$SIGNAL_MOD/pkg/libsignalgo/signalversion/version.go")"
echo "== libsignal $VERSION"
curl -fsSL -o "$C/flatpak-gen/libsignal-Cargo.lock" \
	"https://raw.githubusercontent.com/signalapp/libsignal/$VERSION/Cargo.lock"
"${CARGO_GEN[@]}" "$C/flatpak-gen/libsignal-Cargo.lock" -o "$ICI/libsignal-cargo-sources.json"
COMMIT="$(git ls-remote https://github.com/signalapp/libsignal.git "refs/tags/$VERSION^{}" | cut -f1)"
[[ -n "$COMMIT" ]] || COMMIT="$(git ls-remote https://github.com/signalapp/libsignal.git "refs/tags/$VERSION" | cut -f1)"

# ---- The Go bridges ----
for pont in pont pont-meta pont-ig pont-threads pont-wa pont-signal pont-x pont-telegram pont-bluesky pont-discord pont-reddit pont-tiktok pont-linkedin \
	pont-slack pont-groupme pont-irc pont-matrix pont-mastodon pont-xmpp pont-zulip pont-snapchat; do
	echo "== go/$pont"
	sortie="$ICI/go/$pont"
	rm -rf "$C/flatpak-gen/$pont"
	mkdir -p "$C/flatpak-gen/$pont" "$sortie"
	(cd "$PROJET" && "$C/gopath/bin/flatpak-go-mod" -json -dest-pref "$pont/" -out "$C/flatpak-gen/$pont" "./$pont")
	cp "$C/flatpak-gen/$pont/modules.txt" "$sortie/modules.txt"
	# The modules.txt entry: a path relative to the manifest (flatpak/).
	"$C/fpvenv/bin/python" -I - "$C/flatpak-gen/$pont/go.mod.json" "$sortie/sources.json" "go/$pont/modules.txt" <<'PY'
import json, sys
src, dst, chemin = sys.argv[1:]
with open(src, encoding="utf-8") as f:
    sources = json.load(f)
for s in sources:
    if s.get("type") == "file" and s.get("path") == "modules.txt":
        s["path"] = chemin
with open(dst, "w", encoding="utf-8") as f:
    json.dump(sources, f, indent=4)
    f.write("\n")
PY
done

# ---- Snapchat's Node helper (npm) ----
echo "== node/snapchat-helper-sources.json"
mkdir -p "$ICI/node"
(cd "$C/flatpak-builder-tools/node" && PYTHONPATH="$PWD" "$C/fpvenv/bin/python" -m flatpak_node_generator \
	npm "$PROJET/pont-snapchat/helper/package-lock.json" -o "$ICI/node/snapchat-helper-sources.json")
echo "snapcap-native: check the manifest's commit against pont-snapchat/helper/package.json (snapcap.commit):"
sed -n 's/.*"commit": *"\([0-9a-f]*\)".*/  \1/p' "$PROJET/pont-snapchat/helper/package.json"

echo
echo "libsignal: tag $VERSION, commit $COMMIT"
echo "Check both against the libsignal module in net.jasette.Jasette.yml."
