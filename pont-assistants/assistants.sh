#!/bin/sh
set -eu
cd "$(dirname "$0")"
umask 077
base="${JASETTE_DATA:-${XDG_DATA_HOME:-$HOME/.local/share}/jasette}/serveur"
confirmer() {
  printf '%s\n' "$1"
  IFS= read -r reponse && [ "$reponse" = oui ] || exit 3
}
# Invoked directly by the native account row. No standalone launcher.
[ "$#" -eq 2 ] || exit 1
id=$1
action=$2
case "$id" in dots|grok-bot|muse) ;; *) exit 1 ;; esac
case "$action" in connecter|deconnecter) ;; *) exit 1 ;; esac
dir="$base/$id"
mkdir -p "$dir"
exec 9>"$dir/connexion.lock"
flock -n 9 || exit 1
if [ "$action" = deconnecter ]; then
  confirmer deconnecter
fi
if [ "$id" = dots ]; then
  /usr/bin/python3 ./dots.py "$base" "$action" || {
    code=$?
    [ "$code" = 2 ] && exit 0
    exit "$code"
  }
  exit 0
fi
case "$action" in
  deconnecter)
    rm -f "$dir/session.json"
    if [ "$id" = muse ] && [ -d "$dir/profil" ]; then
      # Detach the dedicated profile before deleting its local browser state.
      mv "$dir/profil" "$dir/retrait-$$"
      rm -rf -- "$dir/retrait-$$"
    fi
    exit 0 ;;
esac
if test -f "$dir/session.json"; then
  confirmer remplacer
fi
if [ "$id" = grok-bot ]; then
  confirmer autoriser
fi
if test -f "$dir/session.json"; then
  rm -f "$dir/session.json"
  # Allow the server to release the dedicated Chrome profile.
  if [ "$id" = muse ]; then
    for i in $(seq 1 60); do
      [ -L "$dir/profil/SingletonLock" ] || break
      sleep 1
    done
  fi
fi
if [ "$id" = muse ] && [ ! -S "$dir/relais.sock" ] && [ -d "/run/systemd/system" ]; then
  sh ./muse-service.sh
fi
exec node "./$id.mjs" "$dir" connexion menu
