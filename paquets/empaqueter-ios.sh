#!/usr/bin/env bash
# Jasette — the iOS app (a client for a Jasette server), built on the Mac from this PC:
#   .cache/paquets/jasette-<version>-ios.ipa   UNSIGNED .ipa, for AltStore / SideStore
#                                               (which re-sign it with the user's Apple ID)
#
#   paquets/empaqueter-ios.sh               the .ipa
#   paquets/empaqueter-ios.sh simulateur    only Jasette.app for the simulator (testing)
#   paquets/empaqueter-ios.sh appareil      Jasette.app SIGNED for development (push in
#                                           APNs' sandbox), installed on the iPhone plugged
#                                           into the Mac (see ios/README.md, « Sur un vrai iPhone »)
#   paquets/empaqueter-ios.sh appstore      Release archive signed for distribution, exported
#                                           for App Store Connect and SENT there with the Mac's
#                                           Xcode account (see ios/README.md, « App Store »);
#                                           JASETTE_ENVOYER=non: archive and export only
#
# 1. rsync ios/ to the Mac (~/Developer/jasette-ios/src);
# 2. wait: no build while another one is running (cargo, rustc,
#    construire.sh of the macOS package) — the Mac has already crashed under the load;
# 3. ssh: ios/construire-ios.sh under caffeinate -i (xcodebuild -jobs 4);
# 4. the .ipa comes back into .cache/paquets/.
# Variables: JASETTE_VERSION (default: Cargo.toml; App Store needs a higher one than the last approved), JASETTE_MAC, the ssh host (default: macminitc). XcodeGen must be in
# ~/Developer/jasette-ios/outils/xcodegen (see ios/README.md).
set -euo pipefail
umask 022

ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
DEPOT="$(dirname "$(git -C "$PROJET" rev-parse --path-format=absolute --git-common-dir)")"
SORTIE="${JASETTE_PAQUETS:-$DEPOT/.cache/paquets}"
MAC="${JASETTE_MAC:-macminitc}"
DISTANT="Developer/jasette-ios"
MODE="${1:-ipa}"
mkdir -p "$SORTIE"
cd "$PROJET"

VERSION="${JASETTE_VERSION:-$(sed -n 's/^version = "\(.*\)"/\1/p' Cargo.toml | head -1)}"
[[ -n "$VERSION" ]] || { echo "version introuvable dans Cargo.toml" >&2; exit 1; }
BUILD="$(git rev-list --count HEAD)"
IPA="jasette-$VERSION-ios.ipa"
echo "== Jasette iOS $VERSION ($BUILD), sur $MAC"

echo "== rsync → $MAC:~/$DISTANT/src"
ssh "$MAC" "mkdir -p ~/$DISTANT/src ~/$DISTANT/assets/appels"
rsync -a assets/appels/appel.html "$MAC:$DISTANT/assets/appels/"
rsync -a --delete --exclude Jasette.xcodeproj --exclude .DS_Store ios/ "$MAC:$DISTANT/src/"

echo "== attente d'une autre compilation sur le Mac, s'il y en a une"
ssh "$MAC" 'n=0; while pgrep -x cargo >/dev/null || pgrep -x rustc >/dev/null || pgrep -f "construire[.]sh" >/dev/null || pgrep -x xcodebuild >/dev/null; do
	[ $n -eq 0 ] && echo "   une compilation tourne : on attend…"; n=$((n+1)); sleep 20; done'

q() { printf '%q' "$1"; }
ENV="JASETTE_VERSION=$(q "$VERSION") JASETTE_BUILD=$(q "$BUILD") JASETTE_IPA=$(q "$IPA")"
# appareil: the Team ID, the device, and JASETTE_INSTALLER=non (build only);
# appstore: the Team ID and JASETTE_ENVOYER=non (nothing sent to Apple).
for v in JASETTE_EQUIPE JASETTE_APPAREIL JASETTE_INSTALLER JASETTE_ENVOYER; do
	[[ -n "${!v:-}" ]] && ENV+=" $v=$(q "${!v}")"
done
echo "== construction ($MODE)"
# appareil, appstore: a terminal, for the Mac's password (its keychain is locked over ssh).
TTY=()
[[ ( "$MODE" == appareil || "$MODE" == appstore ) && -t 0 ]] && TTY=(-t)
ssh "${TTY[@]}" "$MAC" "cd ~/$DISTANT/src && env $ENV caffeinate -i bash construire-ios.sh $(q "$MODE")"

if [[ "$MODE" == ipa ]]; then
	echo "== rapatriement"
	rsync -a "$MAC:$DISTANT/sortie/$IPA" "$SORTIE/"
	chmod 644 "$SORTIE/$IPA"
	(cd "$SORTIE" && sha256sum "$IPA")
	ls -la "$SORTIE/$IPA"
fi
