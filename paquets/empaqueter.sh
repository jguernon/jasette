#!/usr/bin/env bash
# Jasette — the downloadable packages, into .cache/paquets/:
#   jasette_<version>_amd64.deb              Linux (Debian, Ubuntu…), everything in /usr/lib/jasette
#   jasette-<version>-linux-x86_64.tar.gz    Linux, no install needed (or ./installer.sh into ~/.local)
#   jasette-<version>.apk                    Android, release-signed (if ../signing/ exists)
#   version.json                             the in-app update for Android (MiseAJour.kt):
#                                            versionCode, versionName, URL and SHA-256 of this APK,
#                                            notes from paquets/notes-maj.json
#   version-linux.json                       the in-app update for the desktop app (src/maj.rs):
#                                            versionCode and versionName (read from the binary,
#                                            jasette --version), notes, and for the .deb and the
#                                            .tar.gz: URL, SHA-256, size
#   SHA256SUMS
#
#   paquets/empaqueter.sh            everything
#   paquets/empaqueter.sh --sans-apk Linux only
#   paquets/empaqueter.sh --apk-seul the APK and version.json only (SHA256SUMS redone with
#                                    the Linux packages already there)
#
# Everything compiled or copied stays in .cache/ (never ~/.cache or /tmp):
# .cache/paquets-build/ (binaries, trees), .cache/paquets/ (the result).
# Jasette finds its bridges and login scripts next to its
# executable (pont.rs: chemin(); main.rs: script_connexion_nomme()): so they
# are all kept together, in /usr/lib/jasette (link /usr/bin/jasette).
set -euo pipefail
export GOEXPERIMENT=jsonv2
umask 022

ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
C="$PROJET/.cache"
TRAVAIL="$C/paquets-build"
BIN="$TRAVAIL/bin"
# JASETTE_PAQUETS: another output folder (testing), otherwise .cache/paquets.
SORTIE="${JASETTE_PAQUETS:-$C/paquets}"
APK=1
LINUX=1
[[ "${1:-}" == "--sans-apk" ]] && APK=0
[[ "${1:-}" == "--apk-seul" ]] && LINUX=0

VERSION="$(sed -n 's/^version = "\(.*\)"/\1/p' "$PROJET/Cargo.toml" | head -1)"
[[ -n "$VERSION" ]] || { echo "version introuvable dans Cargo.toml" >&2; exit 1; }
echo "== Jasette $VERSION"

mkdir -p "$BIN" "$SORTIE" "$C/gotmp"
cd "$PROJET"

# --apk-seul: steps 1 to 4 (Linux) are skipped.
if [[ $LINUX == 1 ]]; then

# ---- 1. The desktop app (Rust), release, stripped ----
echo "== jasette (cargo build --release)"
# CARGO_TARGET_DIR honored (otherwise .cache/target, the one from .cargo/config.toml).
CIBLE="${CARGO_TARGET_DIR:-$C/target}"
PATH="$HOME/.cargo/bin:$PATH" cargo build --release
strip -o "$BIN/jasette" "$CIBLE/release/jasette"

# ---- 2. The bridges and the server (Go) ----
export GOMODCACHE="$C/gomod" GOCACHE="$C/gocache" GOPATH="$C/gopath"
export GOTMPDIR="$C/gotmp" TMPDIR="$C/gotmp" GOFLAGS=-modcacherw GOTOOLCHAIN=local
for paire in pont:jasette-pont pont-meta:jasette-meta pont-ig:jasette-ig pont-threads:jasette-threads pont-wa:jasette-wa \
	pont-x:jasette-x pont-telegram:jasette-telegram pont-bluesky:jasette-bluesky pont-discord:jasette-discord pont-reddit:jasette-reddit \
	pont-tiktok:jasette-tiktok pont-linkedin:jasette-linkedin pont-slack:jasette-slack pont-groupme:jasette-groupme \
	pont-irc:jasette-irc pont-matrix:jasette-matrix:goolm pont-mastodon:jasette-mastodon \
	pont-xmpp:jasette-xmpp pont-zulip:jasette-zulip pont-snapchat:jasette-snapchat serveur:jasette-serveur; do
	# dossier:nom[:tags] — Matrix needs the « goolm » tag (pure-Go olm, no libolm).
	IFS=: read -r dossier nom tags <<<"$paire"
	echo "== $nom"
	(cd "$dossier" && GOTOOLCHAIN=auto go build -trimpath ${tags:+-tags "$tags"} -ldflags "-s -w" -o "$BIN/$nom" .)
done

# Signal: libsignal_ffi.a (Rust) first, via pont-signal/build.sh if needed.
echo "== jasette-signal"
if [[ ! -f "$C/libsignal-target/release/libsignal_ffi.a" ]]; then
	sh pont-signal/build.sh
fi
mkdir -p "$C/staticlibs"
ln -sf "$(g++ -print-file-name=libstdc++.a)" "$C/staticlibs/libstdc++.a"
SIGNAL_MOD=$(cd pont-signal && go list -m -f '{{.Dir}}' go.mau.fi/mautrix-signal)
python3 pont-signal/appels_overlay.py "$SIGNAL_MOD" "$C/signal-rtc"
# The single quotes in CGO_LDFLAGS: the project path contains spaces.
(cd pont-signal && CGO_ENABLED=1 LIBRARY_PATH="$C/libsignal-target/release" \
	CGO_LDFLAGS="'-L$C/staticlibs'" \
	go build -modfile="$C/signal-rtc/calls.mod" -trimpath -ldflags '-s -w -extldflags=-static-libgcc' -o "$BIN/jasette-signal" .)

# Snapchat (experimental): its Node helper, from pont-snapchat/helper/preparer.sh
# (npm ci from the lock file + snapcap-native built at the pinned commit; never
# Snap's web bundle, which the bridge downloads from Snap on the user's machine).
# Pure JavaScript: the same folder for every platform. Node itself is not
# shipped: Ubuntu 26.04 / Debian 14 have nodejs >= 22 (Recommends below).
echo "== snapchat-helper"
"$PROJET/pont-snapchat/helper/preparer.sh" --out "$TRAVAIL/snapchat-helper" > "$TRAVAIL/snapchat-helper.log" 2>&1 \
	|| { cat "$TRAVAIL/snapchat-helper.log" >&2; exit 1; }
[[ -f "$TRAVAIL/snapchat-helper/index.mjs" && ! -e "$TRAVAIL/snapchat-helper/vendor/snapcap-native/vendor" ]] \
	|| { echo "snapchat-helper incomplet, ou avec le bundle de Snap" >&2; exit 1; }
# helper DEST: copies the helper folder (files 644, folders 755).
helper() {
	rm -rf "$1"
	cp -R "$TRAVAIL/snapchat-helper" "$1"
	find "$1" -type d -exec chmod 755 {} +
	find "$1" -type f -exec chmod 644 {} +
}

# Keep server workers beside the binary, including their pinned dependencies.
IA="$TRAVAIL/pont-assistants"
mkdir -p "$IA" "$TRAVAIL/connexion"
cp connexion/jasette-connexion-dots.py "$TRAVAIL/connexion/"
cp pont-assistants/{assistants.sh,dots.py,grok-bot.mjs,muse.mjs,muse-service.sh,protocole.mjs,package.json,package-lock.json,installer.sh,sdk.sha256} "$IA/"
sh "$IA/installer.sh"

EXECUTABLES=(jasette jasette-serveur jasette-pont jasette-meta jasette-ig jasette-threads jasette-wa jasette-signal jasette-x jasette-telegram jasette-bluesky jasette-discord jasette-reddit jasette-tiktok jasette-linkedin \
	jasette-slack jasette-groupme jasette-irc jasette-matrix jasette-mastodon jasette-xmpp jasette-zulip jasette-snapchat)
SCRIPTS=(jasette-connexion.py jasette-connexion-dots.py jasette-assistant.py jasette-ordinateur.py jasette-connexion-meta.py jasette-connexion-threads.py jasette-connexion-x.py jasette-connexion-reddit.py jasette-connexion-tiktok.py jasette-connexion-linkedin.py \
	jasette-connexion-slack.py jasette-connexion-groupme.py jasette-connexion-mastodon.py jasette-connexion-matrix.py \
	jasette-connexion-snapchat.py)

# The most recent glibc version required by any of the binaries.
GLIBC="$(for f in "${EXECUTABLES[@]}"; do objdump -T "$BIN/$f"; done | grep -o 'GLIBC_[0-9.]*' | sed 's/GLIBC_//' | sort -Vu | tail -1)"
echo "== glibc demandée : $GLIBC"

# The server's systemd unit, for a given install folder.
unite() {
	local lib="$1"
	printf '%s\n' \
		"# Jasette — le serveur, comme service systemd de l'utilisateur." \
		"#   systemctl --user enable --now jasette-serveur" \
		"#   loginctl enable-linger \"\$USER\"     # pour qu'il tourne sans session ouverte" \
		"# Jumeler un appareil : jasette-serveur --jumeler" \
		"# Journaux :            journalctl --user -u jasette-serveur -f" \
		""
	sed -n '/^\[Unit\]/,$p' serveur/jasette-serveur.service \
		| sed "s|^ExecStart=.*|ExecStart=$lib/jasette-serveur --port 47800 --bin $lib|" \
		| grep -v '^# Bridges are looked for'
}

# The icons: PNGs from 16 to 512, and the SVG.
icones() {
	local dest="$1"
	for png in assets/png/jasette-*.png; do
		local t="${png##*-}"; t="${t%.png}"
		install -Dm644 "$png" "$dest/${t}x${t}/apps/jasette.png"
	done
	install -Dm644 assets/jasette.svg "$dest/scalable/apps/jasette.svg"
}

# ---- 3. The .deb package ----
echo "== .deb"
RACINE="$TRAVAIL/deb"
rm -rf "$RACINE"
mkdir -p "$RACINE/DEBIAN" "$RACINE/usr/lib/jasette" "$RACINE/usr/bin" \
	"$RACINE/usr/share/applications" "$RACINE/usr/lib/systemd/user" "$RACINE/usr/share/doc/jasette"
for f in "${EXECUTABLES[@]}"; do install -m755 "$BIN/$f" "$RACINE/usr/lib/jasette/$f"; done
for f in "${SCRIPTS[@]}"; do install -m755 "connexion/$f" "$RACINE/usr/lib/jasette/$f"; done
install -Dm644 connexion/dots/navigation-dots.js "$RACINE/usr/lib/jasette/dots/navigation-dots.js"
cp -R "$IA" "$RACINE/usr/lib/jasette/pont-assistants"
helper "$RACINE/usr/lib/jasette/snapchat-helper"
ln -s ../lib/jasette/jasette "$RACINE/usr/bin/jasette"
ln -s ../lib/jasette/jasette-serveur "$RACINE/usr/bin/jasette-serveur"
install -m644 "$ICI/jasette.desktop" "$RACINE/usr/share/applications/jasette.desktop"
icones "$RACINE/usr/share/icons/hicolor"
# The reply field in GNOME notifications: installed, turned on by the user.
mkdir -p "$RACINE/usr/share/gnome-shell/extensions/reponse@jasette.net"
install -m644 gnome/reponse@jasette.net/* "$RACINE/usr/share/gnome-shell/extensions/reponse@jasette.net/"
unite /usr/lib/jasette > "$RACINE/usr/lib/systemd/user/jasette-serveur.service"
chmod 644 "$RACINE/usr/lib/systemd/user/jasette-serveur.service"
cat > "$RACINE/usr/share/doc/jasette/copyright" <<EOF
Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/
Upstream-Name: Jasette
Upstream-Contact: https://jonathanguernon.net/jasette/
Source: https://github.com/jguernon/jasette

Files: *
Copyright: 2026 Jonathan Guernon
License: AGPL-3.0-or-later
 Le texte complet de la licence : https://www.gnu.org/licenses/agpl-3.0.txt
 (et le fichier LICENSE des sources).

Files: usr/lib/jasette/snapchat-helper/vendor/snapcap-native/*
Copyright: 2026 codingbutter
License: MIT
 https://github.com/codingbutter/snapcap-native (texte complet :
 usr/lib/jasette/snapchat-helper/vendor/snapcap-native/LICENSE).

Files: usr/lib/jasette/snapchat-helper/node_modules/*
Copyright: their authors (see each package.json and LICENSE file)
License: MIT and BSD-3-Clause and BSD-2-Clause
 happy-dom, tldts, ws, whatwg-mimetype : MIT ; tough-cookie : BSD-3-Clause ;
 entities, webidl-conversions : BSD-2-Clause. Textes complets dans chaque
 dossier de usr/lib/jasette/snapchat-helper/node_modules/.
EOF
printf 'jasette (%s) unstable; urgency=medium\n\n  * Version %s.\n\n -- Jonathan Guernon <https://jonathanguernon.net/jasette/>  %s\n' \
	"$VERSION" "$VERSION" "$(date -R)" | gzip -9n > "$RACINE/usr/share/doc/jasette/changelog.gz"
find "$RACINE" -type d -exec chmod 755 {} +
TAILLE="$(du -sk --exclude=DEBIAN "$RACINE" | cut -f1)"
cat > "$RACINE/DEBIAN/control" <<EOF
Package: jasette
Version: $VERSION
Architecture: amd64
Maintainer: Jonathan Guernon <https://jonathanguernon.net/jasette/>
Installed-Size: $TAILLE
Depends: libc6 (>= $GLIBC), libgcc-s1, libxcb1, libxkbcommon0, libxkbcommon-x11-0, libvulkan1, libwayland-client0, libasound2t64 | libasound2, python3, python3-gi, gir1.2-webkit-6.0, gir1.2-gtk-4.0, python3-pyqt6.qtwebengine
Recommends: mesa-vulkan-drivers | vulkan-icd, libegl1, libwayland-egl1, ffmpeg, pipewire-bin, libnotify-bin, xdg-utils, nodejs (>= 22.13)
Section: net
Priority: optional
Homepage: https://jonathanguernon.net/jasette/
Description: toutes tes messageries dans une seule app
 Jasette rassemble Google Messages (SMS/RCS), Messenger, Instagram,
 Threads, WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit, TikTok, LinkedIn, Slack,
 GroupMe, IRC, Matrix, Mastodon, XMPP, Zulip et Snapchat (expérimental, avec
 Node.js 22 ou plus) dans une seule fenêtre. Il fonctionne seul, comme
 serveur toujours allumé (jasette-serveur, service systemd de
 l'utilisateur) ou comme client d'un serveur Jasette, par un lien TLS
 épinglé. Aucun service tiers : tout passe par tes appareils.
EOF
DEB="$SORTIE/jasette_${VERSION}_amd64.deb"
rm -f "$DEB"
dpkg-deb --root-owner-group -Zxz --build "$RACINE" "$DEB"

# ---- 4. The .tar.gz archive ----
echo "== .tar.gz"
NOM="jasette-$VERSION-linux-x86_64"
ARBRE="$TRAVAIL/tar/$NOM"
rm -rf "$TRAVAIL/tar"
mkdir -p "$ARBRE"
for f in "${EXECUTABLES[@]}"; do install -m755 "$BIN/$f" "$ARBRE/$f"; done
for f in "${SCRIPTS[@]}"; do install -m755 "connexion/$f" "$ARBRE/$f"; done
install -Dm644 connexion/dots/navigation-dots.js "$ARBRE/dots/navigation-dots.js"
cp -R "$IA" "$ARBRE/pont-assistants"
helper "$ARBRE/snapchat-helper"
install -m755 "$ICI/installer.sh" "$ARBRE/installer.sh"
install -m644 "$ICI/jasette.desktop" "$ARBRE/jasette.desktop"
icones "$ARBRE/icons"
mkdir -p "$ARBRE/gnome/reponse@jasette.net"
install -m644 gnome/reponse@jasette.net/* "$ARBRE/gnome/reponse@jasette.net/"
unite @LIB@ > "$ARBRE/jasette-serveur.service"
install -m644 LICENSE "$ARBRE/LICENSE"
cat > "$ARBRE/LISEZMOI.txt" <<EOF
Jasette $VERSION — Linux x86_64
https://jonathanguernon.net/jasette/

Lancer sans installer :   ./jasette
Installer dans ton compte (~/.local, sans sudo) :   ./installer.sh
Désinstaller :   ./installer.sh --retirer

Garde tous les fichiers ensemble : Jasette cherche ses ponts (jasette-pont,
jasette-meta…) et ses fenêtres de connexion (*.py) à côté de lui.

Il faut : glibc $GLIBC ou plus récente (Ubuntu 26.04, Debian 14…), Vulkan,
et pour les fenêtres de connexion : python3-gi, gir1.2-webkit-6.0 et
gir1.2-gtk-4.0. Pour la vue distante du Dot, python3-pyqt6.qtwebengine. Snapchat (expérimental) : Node.js 22 ou plus
(sudo apt install nodejs ; sinon https://nodejs.org/, ou JASETTE_NODE=/chemin/node).

Serveur (facultatif), après ./installer.sh :
  systemctl --user enable --now jasette-serveur
  jasette-serveur --jumeler

Code source (AGPL-3.0) : https://github.com/jguernon/jasette
EOF
TGZ="$SORTIE/$NOM.tar.gz"
find "$TRAVAIL/tar" -type d -exec chmod 755 {} +
# maj::extraire_tgz reads USTAR prefixes but rejects GNU LongLink records.
tar --format=ustar --owner=0 --group=0 --numeric-owner -C "$TRAVAIL/tar" -czf "$TGZ" "$NOM"
# Check the actual package with the desktop updater before publishing its hash.
JASETTE_ARCHIVE_TEST="$TGZ" PATH="$HOME/.cargo/bin:$PATH" \
    cargo test --locked --bin jasette maj::essais::archive_publication -- --ignored --exact

# ---- 4b. version-linux.json: the in-app update for the desktop app ----
# The number comes from the binary itself (build.rs: 10,000 + the number of
# commits, like Android's versionCode): « jasette 1.0.0 (123) 10123 ».
LIGNE="$("$BIN/jasette" --version)"
CODE_LINUX="${LIGNE##* }"
NOM_LINUX="$(sed 's/^jasette //; s/ [0-9]*$//' <<<"$LIGNE")"
[[ "$CODE_LINUX" =~ ^[0-9]+$ && -n "$NOM_LINUX" ]] || { echo "jasette --version illisible : $LIGNE" >&2; exit 1; }
BASE_URL="https://jonathanguernon.net/jasette/telecharger"
python3 -I - "$SORTIE/version-linux.json" "$CODE_LINUX" "$NOM_LINUX" "$ICI/notes-maj.json" \
	"$BASE_URL/$(basename "$DEB")?v=$CODE_LINUX" "$DEB" \
	"$BASE_URL/$(basename "$TGZ")?v=$CODE_LINUX" "$TGZ" <<'PY2'
import hashlib, json, os, sys
sortie, code, nom, notes, url_deb, deb, url_tgz, tgz = sys.argv[1:]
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
v = {"versionCode": int(code), "versionName": nom, "notes": n,
     "deb": paquet(url_deb, deb), "targz": paquet(url_tgz, tgz)}
with open(sortie + ".tmp", "w", encoding="utf-8") as f:
    json.dump(v, f, ensure_ascii=False, indent=2)
    f.write("\n")
os.replace(sortie + ".tmp", sortie)
PY2
chmod 644 "$SORTIE/version-linux.json"
echo "== version-linux.json"
cat "$SORTIE/version-linux.json"

fi # LINUX

# ---- 5. The Android APK, release-signed, and its version.json ----
if [[ $APK == 1 ]]; then
	echo "== APK"
	"$PROJET/android/compiler.sh" --release
	APK_SORTIE="$SORTIE/jasette-$VERSION.apk"
	cp "$C/jasette-$VERSION-release.apk" "$APK_SORTIE"

	# The SDK tools (read-only on the APK): apksigner and aapt2 from the most recent build-tools.
	SDK="$(sed -n 's/^sdk.dir=//p' "$PROJET/android/local.properties" 2>/dev/null)"
	SDK="${SDK:-${ANDROID_HOME:-$HOME/Android/Sdk}}"
	OUTILS="$(ls -d "$SDK"/build-tools/*/ | sort -V | tail -1)"
	# An unsigned APK (or one signed with the debug key) must never go into version.json.
	CERT="$("$OUTILS/apksigner" verify --print-certs "$APK_SORTIE" | sed -n 's/^Signer #1 certificate DN: //p')"
	[[ -n "$CERT" ]] || { echo "APK non signé : version.json non écrit" >&2; exit 1; }
	if [[ "$CERT" == *"Android Debug"* ]]; then
		echo "APK signé par la clé de débogage : version.json non écrit" >&2; exit 1
	fi
	BADGE="$("$OUTILS/aapt2" dump badging "$APK_SORTIE" | sed -n 1p)"
	CODE="$(sed -n "s/.* versionCode='\([0-9]*\)'.*/\1/p" <<<"$BADGE")"
	NOM="$(sed -n "s/.* versionName='\([^']*\)'.*/\1/p" <<<"$BADGE")"
	[[ -n "$CODE" && -n "$NOM" ]] || { echo "versionCode illisible dans l'APK" >&2; exit 1; }
	SHA="$(sha256sum "$APK_SORTIE" | cut -d' ' -f1)"
	TAILLE_APK="$(stat -c %s "$APK_SORTIE")"
	# The APK's public URL (the site's jasette/telecharger/); ?v= bypasses caches.
	URL="https://jonathanguernon.net/jasette/telecharger/jasette-$VERSION.apk?v=$CODE"
	python3 -I - "$SORTIE/version.json" "$CODE" "$NOM" "$URL" "$SHA" "$TAILLE_APK" "$ICI/notes-maj.json" <<'PY'
import json, os, sys
sortie, code, nom, url, sha, taille, notes = sys.argv[1:]
n = {"fr": "", "en": ""}
if os.path.isfile(notes):
    with open(notes, encoding="utf-8") as f:
        lu = json.load(f)
    n = {"fr": str(lu.get("fr", "")).strip(), "en": str(lu.get("en", "")).strip()}
v = {"versionCode": int(code), "versionName": nom, "url": url, "sha256": sha,
     "taille": int(taille), "notes": n}
with open(sortie + ".tmp", "w", encoding="utf-8") as f:
    json.dump(v, f, ensure_ascii=False, indent=2)
    f.write("\n")
os.replace(sortie + ".tmp", sortie)
PY
	chmod 644 "$SORTIE/version.json"
	echo "== version.json"
	cat "$SORTIE/version.json"
fi

# ---- 6. The checksums ----
cd "$SORTIE"
rm -f SHA256SUMS
shopt -s nullglob
sha256sum -- *.deb *.tar.gz *.apk > SHA256SUMS
shopt -u nullglob
echo "== $SORTIE"
ls -la "$SORTIE"
cat SHA256SUMS
