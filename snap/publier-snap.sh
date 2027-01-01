#!/usr/bin/env bash
# Jasette — the snap (Snap Store name: jasette), built from the release binaries.
#
#   snap/publier-snap.sh                       build .cache/snap/jasette_<version>+<build>_amd64.snap
#                                              (reuses paquets/empaqueter.sh's binaries if they
#                                              match Cargo.toml's version, otherwise runs
#                                              paquets/empaqueter.sh --sans-apk first)
#   snap/publier-snap.sh --reconstruire        always run paquets/empaqueter.sh --sans-apk first
#   snap/publier-snap.sh --envoyer [canal]     build, then upload to the Snap Store and release
#                                              on <canal> (default: edge). Without --envoyer,
#                                              nothing ever leaves this computer.
#
# Everything stays in .cache/snap/ (never ~/.cache or /tmp): the snapcraft project
# (projet/: a copy of snap/snapcraft.yaml, the icon, racine/ the file tree), its
# parts/stage/prime, snapcraft's own cache and logs, and the .snap.
# The build uses --destructive-mode: this host is Ubuntu 26.04 like core26, and
# neither LXD nor Multipass is needed (nor root).
set -euo pipefail
umask 022

ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
C="$PROJET/.cache"
S="$C/snap"
BIN="$C/paquets-build/bin"

ENVOYER=0
CANAL=edge
RECONSTRUIRE=0
while [[ $# -gt 0 ]]; do
	case "$1" in
		--envoyer) ENVOYER=1; [[ -n "${2:-}" && "${2:0:1}" != "-" ]] && { CANAL="$2"; shift; } ;;
		--reconstruire) RECONSTRUIRE=1 ;;
		*) echo "option inconnue : $1" >&2; exit 2 ;;
	esac
	shift
done

VERSION="$(sed -n 's/^version = "\(.*\)"/\1/p' "$PROJET/Cargo.toml" | head -1)"
[[ -n "$VERSION" ]] || { echo "version introuvable dans Cargo.toml" >&2; exit 1; }

# The 21 bridges (no jasette-serveur: the server role needs a systemd user
# service, which a snap can't install; the app hides it and points to the .deb).
PONTS=(jasette-pont jasette-meta jasette-ig jasette-threads jasette-wa jasette-signal jasette-x jasette-telegram jasette-bluesky jasette-discord jasette-reddit jasette-tiktok jasette-linkedin
	jasette-slack jasette-groupme jasette-irc jasette-matrix jasette-mastodon jasette-xmpp jasette-zulip jasette-snapchat)
SCRIPTS=(jasette-connexion.py jasette-connexion-dots.py jasette-assistant.py jasette-ordinateur.py jasette-connexion-meta.py jasette-connexion-threads.py jasette-connexion-x.py jasette-connexion-reddit.py jasette-connexion-tiktok.py jasette-connexion-linkedin.py
	jasette-connexion-slack.py jasette-connexion-groupme.py jasette-connexion-mastodon.py jasette-connexion-matrix.py
	jasette-connexion-snapchat.py)
# Snapchat's Node helper, prepared by paquets/empaqueter.sh (Node: the nodejs
# stage-package, see snapcraft.yaml).
HELPER="$C/paquets-build/snapchat-helper"

# ---- 1. The release binaries ----
binaires_a_jour() {
	[[ -x "$BIN/jasette" ]] || return 1
	local ligne
	ligne="$("$BIN/jasette" --version 2>/dev/null)" || return 1
	[[ "$ligne" == "jasette $VERSION "* ]] || return 1
	for f in "${PONTS[@]}"; do [[ -x "$BIN/$f" ]] || return 1; done
	[[ -f "$HELPER/index.mjs" ]] || return 1
}
if [[ $RECONSTRUIRE == 1 ]] || ! binaires_a_jour; then
	echo "== paquets/empaqueter.sh --sans-apk"
	"$PROJET/paquets/empaqueter.sh" --sans-apk
fi
binaires_a_jour || { echo "binaires absents ou pas à la version $VERSION dans $BIN" >&2; exit 1; }
echo "== $("$BIN/jasette" --version)"

# ---- 2. The snapcraft project ----
# craft-parts (snapcraft's builder) runs its build scripts by paths it doesn't
# quote: the project folder, and TMPDIR, must have no spaces. This repository
# lives under « Projects CODE 2 », so the project goes to the deepest ancestor
# folder without spaces, on the same disk (JASETTE_SNAP_TRAVAIL to choose another),
# and its parts/, stage/, prime/ are removed after a successful pack. Without
# spaces in the path, it stays in .cache/snap/projet.
if [[ -n "${JASETTE_SNAP_TRAVAIL:-}" ]]; then
	P="$JASETTE_SNAP_TRAVAIL"
elif [[ "$S" != *" "* ]]; then
	P="$S/projet"
else
	base="$S"
	while [[ "$base" == *" "* ]]; do base="$(dirname "$base")"; done
	P="$base/.jasette-snap-travail"
fi
[[ "$P" != *" "* ]] || { echo "dossier de travail avec des espaces : $P" >&2; exit 1; }
echo "== projet snapcraft : $P"
rm -rf "$P/racine" "$P/snap"
mkdir -p "$P/snap/gui" "$P/racine/usr/lib/jasette" "$P/racine/usr/share/applications"
cp "$ICI/snapcraft.yaml" "$P/snap/snapcraft.yaml"
install -m644 "$PROJET/assets/jasette.svg" "$P/snap/gui/jasette.svg"
L="$P/racine/usr/lib/jasette"
install -m755 "$BIN/jasette" "$L/jasette"
for f in "${PONTS[@]}"; do install -m755 "$BIN/$f" "$L/$f"; done
for f in "${SCRIPTS[@]}"; do install -m755 "$PROJET/connexion/$f" "$L/$f"; done
install -Dm644 "$PROJET/connexion/dots/navigation-dots.js" "$L/dots/navigation-dots.js"
cp -R "$HELPER" "$L/snapchat-helper"
find "$L/snapchat-helper" -type d -exec chmod 755 {} +
find "$L/snapchat-helper" -type f -exec chmod 644 {} +
install -m644 "$PROJET/LICENSE" "$L/LICENSE"
# The desktop file: the .deb's, with the snap's icon and window class
# (src/main.rs id_bureau(): GPUI's app_id is « jasette_jasette » inside the
# snap, the name snapd gives the installed desktop file).
sed -e 's|^Icon=.*|Icon=${SNAP}/meta/gui/icon.svg|' \
	-e 's|^StartupWMClass=.*|StartupWMClass=jasette_jasette|' \
	"$PROJET/paquets/jasette.desktop" > "$P/racine/usr/share/applications/jasette.desktop"

# ---- 3. Pack ----
# The snap's version, as snapcraft.yaml computes it: « 1.0.1 (339) » → 1.0.1+339.
VERSION_SNAP="$("$BIN/jasette" --version | sed -n 's/^jasette \([^ ]*\) (\([0-9]*\)).*/\1+\2/p')"
SORTIE="$S/jasette_${VERSION_SNAP}_amd64.snap"
rm -f "$SORTIE"
echo "== snapcraft pack (destructive mode, core26 = this host)"
(
	cd "$P"
	export XDG_CACHE_HOME="$S/xdg-cache" XDG_STATE_HOME="$S/xdg-state"
	export TMPDIR="$P/tmp"
	mkdir -p "$TMPDIR"
	snapcraft clean --destructive-mode >/dev/null 2>&1 || true
	snapcraft pack --destructive-mode --output "$P/jasette.snap"
	mv "$P/jasette.snap" "$SORTIE"
	# The work folders are big (stage-packages, prime): not kept.
	snapcraft clean --destructive-mode >/dev/null 2>&1 || true
	rm -rf "$TMPDIR" "$P/racine" "$P/snap"
)
rmdir "$P" 2>/dev/null || true
ls -la "$SORTIE"

# ---- 4. Sanity checks of the .snap ----
echo "== contenu"
LISTE="$(unsquashfs -l "$SORTIE")"
manque=0
for f in usr/lib/jasette/jasette "${PONTS[@]/#/usr/lib/jasette/}" "${SCRIPTS[@]/#/usr/lib/jasette/}" \
	meta/gui/icon.svg meta/gui/jasette.desktop meta/snap.yaml usr/bin/ffmpeg usr/bin/ffplay usr/bin/notify-send \
	usr/bin/node usr/lib/jasette/snapchat-helper/index.mjs usr/lib/jasette/snapchat-helper/vendor/snapcap-native/dist/index.js \
	snap/command-chain/desktop-launch snap/command-chain/gpu-2604-wrapper; do
	grep -qx "squashfs-root/$f" <<<"$LISTE" || { echo "MANQUE : $f" >&2; manque=1; }
done
[[ $manque == 0 ]] || exit 1
# Snap's web bundle is never shipped (pont-snapchat/INTEGRATION.md §1 bis).
if grep -q '^squashfs-root/usr/lib/jasette/snapchat-helper/vendor/snapcap-native/vendor' <<<"$LISTE"; then
	echo "le bundle de Snap est dans le snap" >&2; exit 1
fi
echo "complet"
# snapcraft's linters already ran during the pack (« Lint warnings » above);
# `snapcraft lint <file>` would need LXD.
if command -v review-tools.snap-review >/dev/null; then
	echo "== snap-review"
	review-tools.snap-review "$SORTIE" || true
fi

# ---- 5. Upload (only with --envoyer) ----
if [[ $ENVOYER == 1 ]]; then
	echo "== snapcraft upload --release=$CANAL"
	snapcraft upload --release="$CANAL" "$SORTIE"
else
	echo "== non envoyé (ajouter --envoyer [canal] pour le Snap Store)"
fi
