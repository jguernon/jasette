#!/bin/sh
# Jasette — installs into your account, without sudo (.tar.gz archive).
#   ./installer.sh              installs into ~/.local (lib/jasette, bin, applications, icons)
#   ./installer.sh --retirer    uninstalls (your data in ~/.local/share/jasette stays)
# For a system-wide install, prefer the .deb package.
set -eu
ICI=$(cd "$(dirname "$0")" && pwd)
PREFIXE="${PREFIXE:-$HOME/.local}"
LIB="$PREFIXE/lib/jasette"
UNITE="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user/jasette-serveur.service"

if [ "${1:-}" = "--retirer" ]; then
	systemctl --user disable --now jasette-serveur 2>/dev/null || true
	rm -rf "$LIB"
	rm -f "$PREFIXE/bin/jasette" "$PREFIXE/bin/jasette-serveur" \
		"$PREFIXE/share/applications/jasette.desktop" "$UNITE"
	rm -rf "$PREFIXE/share/gnome-shell/extensions/reponse@jasette.net"
	find "$PREFIXE/share/icons/hicolor" -name 'jasette.*' -delete 2>/dev/null || true
	echo "Jasette est retiré. Tes données (~/.local/share/jasette) sont gardées."
	exit 0
fi

mkdir -p "$LIB" "$PREFIXE/bin" "$PREFIXE/share/applications"
for f in jasette jasette-serveur jasette-pont jasette-meta jasette-ig jasette-threads jasette-wa jasette-signal jasette-x jasette-telegram jasette-bluesky jasette-discord jasette-reddit jasette-tiktok jasette-linkedin \
	jasette-slack jasette-groupme jasette-irc jasette-matrix jasette-mastodon jasette-xmpp jasette-zulip jasette-snapchat \
	jasette-connexion.py jasette-connexion-dots.py jasette-assistant.py jasette-ordinateur.py jasette-connexion-meta.py jasette-connexion-threads.py jasette-connexion-x.py jasette-connexion-reddit.py jasette-connexion-tiktok.py jasette-connexion-linkedin.py \
	jasette-connexion-slack.py jasette-connexion-groupme.py jasette-connexion-mastodon.py jasette-connexion-matrix.py \
	jasette-connexion-snapchat.py; do
	install -m 755 "$ICI/$f" "$LIB/$f"
done
install -Dm644 "$ICI/dots/navigation-dots.js" "$LIB/dots/navigation-dots.js"
if [ -d "$ICI/pont-assistants" ]; then
    mkdir -p "$LIB/pont-assistants"
    cp -R "$ICI/pont-assistants/." "$LIB/pont-assistants/"
fi
# Snapchat's Node helper (experimental): replaced as a whole, never merged.
if [ -d "$ICI/snapchat-helper" ]; then
	rm -rf "$LIB/snapchat-helper.ancien" "$LIB/snapchat-helper.nouveau"
	cp -R "$ICI/snapchat-helper" "$LIB/snapchat-helper.nouveau"
	[ -d "$LIB/snapchat-helper" ] && mv "$LIB/snapchat-helper" "$LIB/snapchat-helper.ancien"
	mv "$LIB/snapchat-helper.nouveau" "$LIB/snapchat-helper"
	rm -rf "$LIB/snapchat-helper.ancien"
fi
ln -sf "$LIB/jasette" "$PREFIXE/bin/jasette"
ln -sf "$LIB/jasette-serveur" "$PREFIXE/bin/jasette-serveur"
sed "s|^Exec=.*|Exec=$LIB/jasette|" "$ICI/jasette.desktop" > "$PREFIXE/share/applications/jasette.desktop"
(cd "$ICI/icons" && find . -type f) | while read -r i; do
	install -Dm644 "$ICI/icons/$i" "$PREFIXE/share/icons/hicolor/$i"
done
# The reply field in GNOME notifications (turned on in the Extensions app).
if [ -d "$ICI/gnome/reponse@jasette.net" ]; then
	for i in "$ICI"/gnome/reponse@jasette.net/*; do
		install -Dm644 "$i" "$PREFIXE/share/gnome-shell/extensions/reponse@jasette.net/$(basename "$i")"
	done
fi
mkdir -p "$(dirname "$UNITE")"
sed "s|@LIB@|$LIB|g" "$ICI/jasette-serveur.service" > "$UNITE"
systemctl --user daemon-reload 2>/dev/null || true
echo "Jasette est installé dans $LIB."
echo "Lance-le depuis le menu, ou : $PREFIXE/bin/jasette"
echo "Serveur (facultatif) : systemctl --user enable --now jasette-serveur"
if ! command -v node >/dev/null 2>&1 || [ "$(node -p 'process.versions.node.split(".")[0]' 2>/dev/null || echo 0)" -lt 22 ]; then
	echo "Snapchat (expérimental) demande Node.js 22 ou plus : sudo apt install nodejs (ou https://nodejs.org/)."
fi
