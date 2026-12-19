#!/usr/bin/env bash
# Jasette — the Windows packages (x86_64), built from Linux, into .cache/paquets/:
#   jasette-<version>-windows-x86_64.zip         portable: everything in one folder, to unzip
#   jasette-<version>-windows-x86_64-setup.exe   installer (Inno Setup), into the user's
#                                                account, without administrator rights
#   version-windows.json                         the in-app update (src/maj_windows.rs):
#                                                versionCode, versionName, notes, and the zip:
#                                                URL, SHA-256, size
#   SHA256SUMS-windows                           the checksums of these two packages (SHA256SUMS,
#                                                the one from empaqueter.sh, is not touched)
#
#   paquets/empaqueter-windows.sh               everything
#   paquets/empaqueter-windows.sh --sans-setup  without the installer
#
# The tools (no sudo):
#   - cargo-xwin (cargo install cargo-xwin): the x86_64-pc-windows-msvc target with the Windows
#     CRT and SDK, downloaded once into .cache/xwin (Microsoft license accepted
#     by XWIN_ACCEPT_LICENSE=1); clang-cl, llvm-lib and llvm-rc from LLVM (/usr/lib/llvm-*);
#     lld-link: rust-lld from rustup (a link in .cache/xwin-bin);
#   - Go (GOOS=windows, CGO_ENABLED=0) for the bridges;
#   - wine: fxc.exe (GPUI's shaders, see paquets/windows/shaders-gpui.sh) and
#     Inno Setup's ISCC.exe (downloaded once, installed in the .cache/wine prefix).
#
# No Signal on Windows (cross-compiling libsignal: not yet), and no
# Jasette server (jasette-serveur and systemd stay on Linux; client mode works).
#
# Everything compiled or downloaded stays in .cache/ (never ~/.cache or /tmp):
# .cache/target-windows (Rust), .cache/paquets-build/windows (binaries, tree),
# .cache/paquets (the result). From a git worktree kept in .cache, it is the
# main repo's .cache.
set -euo pipefail
export GOEXPERIMENT=jsonv2
umask 022

ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
C="$(dirname "$(git -C "$PROJET" rev-parse --path-format=absolute --git-common-dir)")/.cache"
export JASETTE_CACHE="$C"
TRAVAIL="$C/paquets-build/windows"
BIN="$TRAVAIL/bin"
SORTIE="${JASETTE_PAQUETS:-$C/paquets}"
SETUP=1
[[ "${1:-}" == "--sans-setup" ]] && SETUP=0
CIBLE_RUST=x86_64-pc-windows-msvc

VERSION="$(sed -n 's/^version = "\(.*\)"/\1/p' "$PROJET/Cargo.toml" | head -1)"
[[ -n "$VERSION" ]] || { echo "version introuvable dans Cargo.toml" >&2; exit 1; }
# The same number as build.rs (10,000 + the number of commits).
NUMERO="$(git -C "$PROJET" rev-list --count HEAD)"
CODE=$((10000 + NUMERO))
NOM_VERSION="$VERSION ($NUMERO)"
echo "== Jasette $NOM_VERSION — Windows x86_64"

mkdir -p "$BIN" "$SORTIE" "$C/gotmp" "$C/xwin-bin"
cd "$PROJET"

# ---- 0. Tooling ----
LLVM="$(ls -d /usr/lib/llvm-*/bin 2>/dev/null | sort -V | tail -1)"
RUST_LLD="$(ls "$HOME"/.rustup/toolchains/stable-*/lib/rustlib/*/bin/rust-lld 2>/dev/null | head -1)"
[[ -x "$C/xwin-bin/lld-link" || -z "$RUST_LLD" ]] || ln -sf "$RUST_LLD" "$C/xwin-bin/lld-link"
export PATH="$C/xwin-bin:$HOME/.cargo/bin:${LLVM:+$LLVM:}$PATH"
export XWIN_CACHE_DIR="$C/xwin" XWIN_ACCEPT_LICENSE=1
export CARGO_TARGET_DIR="$C/target-windows"
# The Visual C++ CRT linked into the executable: nothing to install alongside (VCRUNTIME140.dll).
export RUSTFLAGS="-C target-feature=+crt-static"
export WINEPREFIX="$C/wine" WINEDEBUG="${WINEDEBUG:-fixme-all}"
for outil in cargo-xwin clang-cl llvm-lib llvm-rc lld-link go wine zip; do
	command -v "$outil" >/dev/null || { echo "outil manquant : $outil" >&2; exit 1; }
done

# ---- 1. The desktop app (Rust) ----
# gpui_windows only precompiles its shaders on a Windows machine: we
# make them (fxc.exe under wine), then drop them into its OUT_DIR and rerun.
GPUI_V="$(awk '/^name = "gpui-pre-windows"$/{getline; gsub(/version = |"/,""); print; exit}' Cargo.lock)"
GPUI_SRC="$(ls -d "${CARGO_HOME:-$HOME/.cargo}"/registry/src/*/gpui-pre-windows-"$GPUI_V"/src 2>/dev/null | head -1 || true)"
if [[ -z "$GPUI_SRC" ]]; then
	cargo fetch --target "$CIBLE_RUST" >/dev/null
	GPUI_SRC="$(ls -d "${CARGO_HOME:-$HOME/.cargo}"/registry/src/*/gpui-pre-windows-"$GPUI_V"/src | head -1)"
fi
SHADERS="$C/gpui-shaders/$GPUI_V/shaders_bytes.rs"
[[ -s "$SHADERS" ]] || "$ICI/windows/shaders-gpui.sh" "$GPUI_SRC" "$SHADERS"

echo "== jasette.exe (cargo xwin build --release)"
compiler_bureau() {
	local r=0
	cargo xwin build --release --target "$CIBLE_RUST" > "$TRAVAIL/cargo.log" 2>&1 || r=$?
	grep -E '^error' -A6 "$TRAVAIL/cargo.log" | grep -v shaders_bytes || true
	return $r
}
if ! compiler_bureau; then
	if grep -q 'shaders_bytes.rs' "$TRAVAIL/cargo.log"; then
		for d in "$CARGO_TARGET_DIR/$CIBLE_RUST"/release/build/gpui-pre-windows-*/out; do cp "$SHADERS" "$d/"; done
		compiler_bureau || { tail -30 "$TRAVAIL/cargo.log" >&2; exit 1; }
	else
		tail -30 "$TRAVAIL/cargo.log" >&2; exit 1
	fi
fi
cp "$CARGO_TARGET_DIR/$CIBLE_RUST/release/jasette.exe" "$BIN/jasette.exe"

# ---- 2. The login window (WebView2), a separate program ----
echo "== jasette-connexion.exe"
(cd connexion/windows && CARGO_TARGET_DIR="$C/target-connexion-windows" \
	cargo xwin build --release --target "$CIBLE_RUST" 2>&1 | grep -E '^error' -A5 || true)
cp "$C/target-connexion-windows/$CIBLE_RUST/release/jasette-connexion.exe" "$BIN/"

# ---- 3. The bridges (Go) ----
export GOMODCACHE="$C/gomod" GOCACHE="$C/gocache" GOPATH="$C/gopath"
export GOTMPDIR="$C/gotmp" TMPDIR="$C/gotmp" GOFLAGS=-modcacherw GOTOOLCHAIN=local
for paire in pont:jasette-pont pont-meta:jasette-meta pont-ig:jasette-ig pont-threads:jasette-threads pont-wa:jasette-wa \
	pont-x:jasette-x pont-telegram:jasette-telegram pont-bluesky:jasette-bluesky pont-discord:jasette-discord \
	pont-reddit:jasette-reddit pont-tiktok:jasette-tiktok pont-linkedin:jasette-linkedin pont-slack:jasette-slack pont-groupme:jasette-groupme \
	pont-irc:jasette-irc pont-matrix:jasette-matrix:goolm pont-mastodon:jasette-mastodon pont-xmpp:jasette-xmpp \
	pont-zulip:jasette-zulip pont-snapchat:jasette-snapchat; do
	# dossier:nom[:tags] — Matrix needs the « goolm » tag (pure-Go olm, no libolm).
	IFS=: read -r dossier nom tags <<<"$paire"
	echo "== $nom.exe"
	(cd "$dossier" && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath ${tags:+-tags "$tags"} -ldflags "-s -w" -o "$BIN/$nom.exe" .)
done
EXECUTABLES=(jasette jasette-connexion jasette-pont jasette-meta jasette-ig jasette-threads jasette-wa jasette-x jasette-telegram \
	jasette-bluesky jasette-discord jasette-reddit jasette-tiktok jasette-linkedin jasette-slack jasette-groupme jasette-irc \
	jasette-matrix jasette-mastodon jasette-xmpp jasette-zulip jasette-snapchat)

# Snapchat (experimental): its Node helper (pure JavaScript, the same folder as
# on Linux; never Snap's web bundle). Node.js itself is not shipped: the bridge
# finds it in the PATH or in %ProgramFiles%\nodejs (nodejs.org's installer).
echo "== snapchat-helper"
"$PROJET/pont-snapchat/helper/preparer.sh" --out "$TRAVAIL/snapchat-helper" > "$TRAVAIL/snapchat-helper.log" 2>&1 \
	|| { cat "$TRAVAIL/snapchat-helper.log" >&2; exit 1; }
[[ -f "$TRAVAIL/snapchat-helper/index.mjs" && ! -e "$TRAVAIL/snapchat-helper/vendor/snapcap-native/vendor" ]] \
	|| { echo "snapchat-helper incomplet, ou avec le bundle de Snap" >&2; exit 1; }

# ---- 4. The portable zip ----
echo "== .zip"
NOM="jasette-$VERSION-windows-x86_64"
ARBRE="$TRAVAIL/arbre/$NOM"
rm -rf "$TRAVAIL/arbre"
mkdir -p "$ARBRE"
for f in "${EXECUTABLES[@]}"; do install -m644 "$BIN/$f.exe" "$ARBRE/$f.exe"; done
cp -R "$TRAVAIL/snapchat-helper" "$ARBRE/snapchat-helper"
find "$ARBRE/snapchat-helper" -type d -exec chmod 755 {} +
find "$ARBRE/snapchat-helper" -type f -exec chmod 644 {} +
install -m644 LICENSE "$ARBRE/LICENSE.txt"
sed 's/$/\r/' > "$ARBRE/LISEZMOI.txt" <<EOF
Jasette $NOM_VERSION — Windows 10 et 11 (x86_64)
https://jonathanguernon.net/jasette/

Lancer : jasette.exe (rien à installer). Garde tous les fichiers ensemble :
Jasette cherche ses ponts (jasette-pont.exe, jasette-meta.exe…) et sa fenêtre de
connexion (jasette-connexion.exe) à côté d'elle.

Tes données : %LOCALAPPDATA%\\jasette (journal : jasette.log).

Il faut : Windows 10 (1809) ou 11, 64 bits, DirectX 11. Pour Messenger,
Instagram, X, Reddit, LinkedIn et « Se connecter avec Google » : le runtime
Microsoft Edge WebView2 (déjà dans Windows 11 et les Windows 10 à jour).

Snapchat (expérimental) : il faut Node.js 22 ou plus (https://nodejs.org/).

Pas encore sous Windows : Signal, le mode « Je suis le serveur Jasette »
(installe le serveur sur une machine Linux et branche-toi comme client),
les messages vocaux (enregistrement) et « Ce que j'écoute ».

Code source (AGPL-3.0) : https://github.com/jguernon/jasette
EOF
ZIP="$SORTIE/$NOM.zip"
rm -f "$ZIP"
# No Unix attributes (-X), folders included: maj_windows.rs reads exactly this format.
(cd "$TRAVAIL/arbre" && TZ=UTC zip -X -9 -q -r "$ZIP" "$NOM")

# ---- 5. The installer (Inno Setup under wine) ----
SETUP_EXE=""
if [[ $SETUP == 1 ]]; then
	echo "== installateur (Inno Setup)"
	ISCC="$WINEPREFIX/drive_c/InnoSetup/ISCC.exe"
	if [[ ! -f "$ISCC" ]]; then
		IS_V=6.7.4
		mkdir -p "$C/telechargements/inno"
		INNO="$C/telechargements/inno/innosetup-$IS_V.exe"
		[[ -f "$INNO" ]] || curl -fsSL -o "$INNO" "https://github.com/jrsoftware/issrc/releases/download/is-${IS_V//./_}/innosetup-$IS_V.exe"
		wine "$INNO" /VERYSILENT /SUPPRESSMSGBOXES /CURRENTUSER /NOICONS '/DIR=C:\InnoSetup' >/dev/null 2>&1
	fi
	(cd "$ICI/windows" && wine "$ISCC" /Q "/DVersion=$VERSION" "/DNumero=$NUMERO" \
		"/DArbre=$(winepath -w "$ARBRE")" "/DSortie=$(winepath -w "$SORTIE")" jasette.iss 2>&1 \
		| grep -v -i 'fixme\|radv' || true)
	SETUP_EXE="$SORTIE/$NOM-setup.exe"
	[[ -f "$SETUP_EXE" ]] || { echo "l'installateur n'a pas été produit" >&2; exit 1; }
fi

# ---- 6. version-windows.json: the in-app update ----
BASE_URL="https://jonathanguernon.net/jasette/telecharger"
python3 -I - "$SORTIE/version-windows.json" "$CODE" "$NOM_VERSION" "$ICI/notes-maj.json" \
	"$BASE_URL/$(basename "$ZIP")?v=$CODE" "$ZIP" \
	"${SETUP_EXE:+$BASE_URL/$(basename "$SETUP_EXE")?v=$CODE}" "$SETUP_EXE" <<'PY'
import hashlib, json, os, sys
sortie, code, nom, notes, url_zip, zip_, url_setup, setup = sys.argv[1:]
n = {"fr": "", "en": ""}
if os.path.isfile(notes):
    with open(notes, encoding="utf-8") as f:
        lu = json.load(f)
    n = {"fr": str(lu.get("fr", "")).strip(), "en": str(lu.get("en", "")).strip()}
def paquet(url, chemin):
    h = hashlib.sha256()
    with open(chemin, "rb") as f:
        for bloc in iter(lambda: f.read(1 << 20), b""):
            h.update(bloc)
    return {"url": url, "sha256": h.hexdigest(), "taille": os.path.getsize(chemin)}
v = {"versionCode": int(code), "versionName": nom, "notes": n, "zip": paquet(url_zip, zip_)}
if setup:
    v["setup"] = paquet(url_setup, setup)
with open(sortie + ".tmp", "w", encoding="utf-8") as f:
    json.dump(v, f, ensure_ascii=False, indent=2)
    f.write("\n")
os.replace(sortie + ".tmp", sortie)
PY
chmod 644 "$SORTIE/version-windows.json" "$ZIP" ${SETUP_EXE:+"$SETUP_EXE"}
echo "== version-windows.json"
cat "$SORTIE/version-windows.json"

# ---- 7. The Windows package checksums ----
cd "$SORTIE"
sha256sum -- "$(basename "$ZIP")" ${SETUP_EXE:+"$(basename "$SETUP_EXE")"} > SHA256SUMS-windows
chmod 644 SHA256SUMS-windows
echo "== $SORTIE"
ls -la "$ZIP" ${SETUP_EXE:+"$SETUP_EXE"} version-windows.json SHA256SUMS-windows
cat SHA256SUMS-windows
