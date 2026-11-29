#!/usr/bin/env bash
# Jasette — a Jasette server filled with MADE-UP conversations, to take
# the Play Store screenshots on a phone or tablet without showing
# real data.
#
#   android/play/serveur-fictif.sh [fr|en]       starts the server (Ctrl+C to stop it)
#   android/play/serveur-fictif.sh --jumeler     in a 2nd terminal: the pairing code
#
# It reuses the fake bridges from the desktop screenshots (.cache/captures/faux-*,
# faux-pont.py, avatars/): no network, no account. Its data stays
# in .cache/serveur-fictif/ (erasable). Port 47801, so as not to disturb a
# real Jasette server on 47800.
#
# On the device: Jasette in « Client » mode, address <this PC's IP>:47801, the
# code from --jumeler. Do it in a guest profile or a 2nd Android
# user (or on a tablet) so as not to touch your real accounts.
set -euo pipefail
ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(cd "$ICI/../.." && pwd)"
CAP="$PROJET/.cache/captures"
D="$PROJET/.cache/serveur-fictif"
SRV="$D/jasette-serveur"
[[ -x "$CAP/faux-google" ]] || { echo "Faux ponts absents : $CAP" >&2; exit 1; }
mkdir -p "$D/data" "$D/media"
# Always rebuilt from serveur/ (Go's cache makes it instant).
(cd "$PROJET/serveur" && GOCACHE="$PROJET/.cache/gocache" GOMODCACHE="$PROJET/.cache/gomod" \
    GOPATH="$PROJET/.cache/gopath" go build -o "$SRV" .)
export JASETTE_DATA="$D/data" JASETTE_MEDIA="$D/media" JASETTE_SERVEUR_PORT=47801
if [[ "${1:-}" == "--jumeler" ]]; then
    exec "$SRV" --jumeler
fi
export FAUX_AVATARS="$CAP/avatars" FAUX_LANGUE="${1:-fr}"
export JASETTE_PONT="$CAP/faux-google" JASETTE_META="$CAP/faux-messenger" JASETTE_IG="$CAP/faux-instagram" \
       JASETTE_WA="$CAP/faux-whatsapp" JASETTE_SIGNAL="$CAP/faux-signal" JASETTE_X="$CAP/faux-x" \
       JASETTE_TELEGRAM="$CAP/faux-telegram" JASETTE_BLUESKY="$CAP/faux-bluesky" \
       JASETTE_DISCORD="$CAP/faux-discord" JASETTE_REDDIT="$CAP/faux-reddit"
echo "Serveur fictif sur le port 47801 ($(hostname -I | awk '{print $1}')), langue ${FAUX_LANGUE}."
exec "$SRV"
