#!/bin/sh
# Install the dedicated user-level Chrome worker for the default server.
set -eu
cd "$(dirname "$0")"
units="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
data="${JASETTE_DATA:-${XDG_DATA_HOME:-$HOME/.local/share}/jasette}/serveur/muse"
umask 077
mkdir -p "$units" "$data"
cat > "$units/jasette-muse.socket" <<UNIT
[Unit]
Description=Jasette — canal privé de Muse
[Socket]
ListenStream=$data/relais.sock
SocketMode=0600
DirectoryMode=0700
Accept=yes
RemoveOnStop=yes
MaxConnections=1
[Install]
WantedBy=sockets.target
UNIT
cat > "$units/jasette-muse@.service" <<UNIT
[Unit]
Description=Jasette — navigateur dédié à Muse
[Service]
Type=exec
ExecStart=/usr/bin/node "$PWD/muse.mjs" "$data" service
StandardInput=socket
StandardOutput=socket
StandardError=journal
UMask=0077
RuntimeDirectory=jasette-muse
RuntimeDirectoryMode=0700
Environment=TMPDIR=%t/jasette-muse
TimeoutStopSec=8
UNIT
systemctl --user daemon-reload
systemctl --user enable --now jasette-muse.socket
