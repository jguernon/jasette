#!/usr/bin/env bash
# Jasette hosted servers — builds and deploys to the droplet (ssh « jasette-hote »).
#   hote/deployer.sh              build jasette-hote, send it and the Linux package's
#                                 server and bridges (.cache/paquets), restart
#   hote/deployer.sh --installer  the first time: also the user, Node (Snapchat),
#                                 the firewall, the systemd unit and Caddy
# On the droplet:
#   /opt/jasette-hote/      jasette-hote
#   /opt/jasette/           jasette-serveur, the bridges, snapchat-helper/
#   /var/lib/jasette-hote/  the servers' data (user « jasette »)
# Journals: ssh jasette-hote journalctl -u jasette-hote -f
set -euo pipefail
ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
C="$PROJET/.cache"
OUT="$C/hote-deploiement"
CIBLE="${JASETTE_HOTE_SSH:-jasette-hote}"
PAQUET="$C/paquets/jasette-$(sed -n 's/^version = "\(.*\)"/\1/p' "$PROJET/Cargo.toml" | head -1)-linux-x86_64.tar.gz"
[[ -f "$PAQUET" ]] || { echo "paquet Linux absent : $PAQUET (paquets/empaqueter.sh)" >&2; exit 1; }

rm -rf "$OUT"
mkdir -p "$OUT/hote" "$OUT/jasette" "$C/gotmp"
export GOMODCACHE="$C/gomod" GOCACHE="$C/gocache" GOPATH="$C/gopath"
export GOTMPDIR="$C/gotmp" TMPDIR="$C/gotmp" GOFLAGS=-modcacherw CGO_ENABLED=0

echo "== jasette-hote"
(cd "$ICI" && GOTOOLCHAIN=local go test ./... >/dev/null && GOTOOLCHAIN=local go build -trimpath -ldflags "-s -w" -o "$OUT/hote/jasette-hote" .)

echo "== serveur et ponts ($(basename "$PAQUET"))"
tar xzf "$PAQUET" -C "$OUT/jasette" --strip-components=1
# Only what a server runs: no interface, icons, login helpers or installer.
(cd "$OUT/jasette" && rm -rf jasette icons installer.sh jasette.desktop jasette-serveur.service jasette-connexion*.py LISEZMOI.txt)

if [[ "${1:-}" == "--installer" ]]; then
	echo "== installation (utilisateur, Node, pare-feu, unité, Caddy)"
	ssh "$CIBLE" 'set -e
		export DEBIAN_FRONTEND=noninteractive
		id jasette >/dev/null 2>&1 || useradd --system --create-home --home-dir /var/lib/jasette-hote --shell /usr/sbin/nologin jasette
		install -d -o jasette -g jasette -m 700 /var/lib/jasette-hote
		install -d -m 755 /opt/jasette-hote /opt/jasette
		command -v caddy >/dev/null || { apt-get update -qq && apt-get install -y -qq caddy; }
		command -v node >/dev/null || apt-get install -y -qq nodejs
		ufw allow OpenSSH >/dev/null; ufw allow 80/tcp >/dev/null; ufw allow 443/tcp >/dev/null; ufw allow 47800/tcp >/dev/null
		ufw --force enable >/dev/null'
	scp -q "$ICI/jasette-hote.service" "$CIBLE:/etc/systemd/system/jasette-hote.service"
	scp -q "$ICI/Caddyfile" "$CIBLE:/etc/caddy/Caddyfile"
	ssh "$CIBLE" 'systemctl daemon-reload && systemctl enable jasette-hote >/dev/null 2>&1; caddy validate --config /etc/caddy/Caddyfile >/dev/null 2>&1 && systemctl reload caddy'
fi

echo "== envoi"
ssh "$CIBLE" 'rm -rf /opt/jasette-hote.nouveau /opt/jasette.nouveau'
rsync -a "$OUT/hote/" "$CIBLE:/opt/jasette-hote.nouveau/"
rsync -a "$OUT/jasette/" "$CIBLE:/opt/jasette.nouveau/"
ssh "$CIBLE" 'set -e
	chown -R root:root /opt/jasette-hote.nouveau /opt/jasette.nouveau
	for d in jasette-hote jasette; do
		rm -rf /opt/$d.ancien
		[ -d /opt/$d ] && mv /opt/$d /opt/$d.ancien
		mv /opt/$d.nouveau /opt/$d
	done
	systemctl restart jasette-hote
	sleep 3
	systemctl is-active jasette-hote'
rm -rf "$OUT"
echo "== fait : https://hote.jasette.net"
