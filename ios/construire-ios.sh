#!/usr/bin/env bash
# Jasette iOS — builds on the Mac (run by paquets/empaqueter-ios.sh):
#   construire-ios.sh ipa          unsigned .ipa → ~/Developer/jasette-ios/sortie/
#   construire-ios.sh simulateur   Jasette.app (Debug) for the iOS simulator
#   construire-ios.sh appareil     Jasette.app (Debug) SIGNED for development (team
#                                  424VAJ2F8A, automatic signing, push in APNs' sandbox),
#                                  installed on the iPhone plugged into the Mac
# Variables: JASETTE_VERSION (1.0.1), JASETTE_BUILD (number of commits),
#             JASETTE_IPA (name of the .ipa file);
#             appareil: JASETTE_EQUIPE (Team ID, 424VAJ2F8A), JASETTE_APPAREIL
#             (devicectl identifier or name; default: the only iPhone/iPad
#             available), JASETTE_INSTALLER=non (build only).
# Everything stays in ~/Developer/jasette-ios (XcodeGen in outils/, DerivedData
# in derive/). Gentle build: -jobs 4.
set -euo pipefail
ICI="$(cd "$(dirname "$0")" && pwd)"
RACINE="$HOME/Developer/jasette-ios"
XG="$RACINE/outils/xcodegen/bin/xcodegen"
VERSION="${JASETTE_VERSION:?version}"
BUILD="${JASETTE_BUILD:?build}"
MODE="${1:-ipa}"
DERIVE="$RACINE/derive"
SORTIE="$RACINE/sortie"
mkdir -p "$SORTIE"

[[ -x "$XG" ]] || { echo "XcodeGen absent : $XG (voir ios/README.md)" >&2; exit 1; }
cd "$ICI"
"$XG" generate --spec project.yml --quiet

COMMUN=(-project Jasette.xcodeproj -scheme Jasette -derivedDataPath "$DERIVE" -jobs 4
	MARKETING_VERSION="$VERSION" CURRENT_PROJECT_VERSION="$BUILD")

case "$MODE" in
ipa)
	ARCHIVE="$SORTIE/Jasette.xcarchive"
	rm -rf "$ARCHIVE"
	xcodebuild "${COMMUN[@]}" -configuration Release -destination 'generic/platform=iOS' \
		-archivePath "$ARCHIVE" archive \
		CODE_SIGNING_ALLOWED=NO CODE_SIGNING_REQUIRED=NO CODE_SIGN_IDENTITY="" -quiet
	APP="$ARCHIVE/Products/Applications/Jasette.app"
	[[ -d "$APP" ]] || { echo "Jasette.app absent de l'archive" >&2; exit 1; }
	T="$SORTIE/ipa"
	rm -rf "$T"
	mkdir -p "$T/Payload"
	cp -R "$APP" "$T/Payload/"
	IPA="${JASETTE_IPA:-Jasette.ipa}"
	rm -f "$SORTIE/$IPA"
	(cd "$T" && zip -qry "$SORTIE/$IPA" Payload)
	/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' -c 'Print :CFBundleVersion' "$APP/Info.plist" 2>/dev/null || true
	rm -rf "$T" "$ARCHIVE"
	ls -la "$SORTIE/$IPA"
	;;
simulateur)
	xcodebuild "${COMMUN[@]}" -configuration Debug -destination 'generic/platform=iOS Simulator' build -quiet
	ls -d "$DERIVE/Build/Products/Debug-iphonesimulator/Jasette.app"
	;;
appareil)
	# Signed: Xcode's account (Settings > Accounts) creates or updates the
	# development certificate and profile (App ID ca.jasette.ios with Push).
	# Over ssh the login keychain is locked (codesign: errSecInternalComponent):
	# it is unlocked first, with the Mac's password typed by the user.
	if [[ -n "${SSH_CONNECTION:-}" ]] && ! security show-keychain-info "$HOME/Library/Keychains/login.keychain-db" >/dev/null 2>&1; then
		echo "== trousseau du Mac verrouillé (ssh) : mot de passe de session du Mac"
		security unlock-keychain "$HOME/Library/Keychains/login.keychain-db"
	fi
	xcodebuild "${COMMUN[@]}" -configuration Debug -destination 'generic/platform=iOS' build -quiet \
		-allowProvisioningUpdates DEVELOPMENT_TEAM="${JASETTE_EQUIPE:-424VAJ2F8A}" \
		CODE_SIGN_STYLE=Automatic CODE_SIGN_IDENTITY="Apple Development"
	APP="$DERIVE/Build/Products/Debug-iphoneos/Jasette.app"
	[[ -d "$APP" ]] || { echo "Jasette.app absent : $APP" >&2; exit 1; }
	codesign -d --entitlements - --xml "$APP" 2>/dev/null | plutil -p - 2>/dev/null | grep -E 'aps-environment|team-identifier' || true
	if [[ "${JASETTE_INSTALLER:-oui}" == non ]]; then
		ls -d "$APP"
		exit 0
	fi
	# The device: JASETTE_APPAREIL, else the only iPhone/iPad available (paired,
	# developer mode on: Settings > Privacy & Security > Developer Mode).
	J="$(mktemp -t jasette-appareils)"
	trap 'rm -f "$J"' EXIT
	xcrun devicectl list devices --quiet --json-output "$J" >/dev/null
	ID="$(/usr/bin/python3 - "$J" "${JASETTE_APPAREIL:-}" <<'PY'
import json, sys
voulu = sys.argv[2]
l = []
for d in json.load(open(sys.argv[1]))["result"]["devices"]:
    nom = d.get("deviceProperties", {}).get("name", "")
    if voulu:
        if voulu in (d.get("identifier"), nom):
            l.append(d)
    elif d.get("hardwareProperties", {}).get("platform") == "iOS" and d.get("connectionProperties", {}).get("pairingState") == "paired":
        l.append(d)
for d in l:
    print(d["identifier"], d.get("deviceProperties", {}).get("name", ""), file=sys.stderr)
if len(l) == 1:
    print(l[0]["identifier"])
PY
)"
	[[ -n "$ID" ]] || { echo "appareil introuvable ou ambigu : JASETTE_APPAREIL=<identifiant> (xcrun devicectl list devices)" >&2; exit 1; }
	echo "== installation sur $ID"
	xcrun devicectl device install app --device "$ID" "$APP"
	;;
*)
	echo "usage : construire-ios.sh ipa|simulateur|appareil" >&2
	exit 2
	;;
esac
