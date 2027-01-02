#!/usr/bin/env bash
# Jasette Android — builds the APK and copies it into ../.cache/.
# Two variants (Gradle flavors, app/build.gradle.kts): « complet » (website,
# GitHub: embedded bridges, standalone mode, phone SMS, in-app update) and
# « play » (Google Play, optional default SMS handler and server-based chat bridges).
#   ./compiler.sh             debug APK, complet  → ../.cache/jasette-debug.apk
#   ./compiler.sh --release   release APK, complet, signed with ../signing/jasette-release.properties
#                             → ../.cache/jasette-<version>-release.apk
#   ./compiler.sh --aab       signed release App Bundle, play (Google Play upload key)
#                             → ../.cache/paquets/jasette-<version>.aab
#   ./compiler.sh --play      debug APK, play     → ../.cache/jasette-play-debug.apk
#   ./compiler.sh --play --release
#                             release APK, play   → ../.cache/jasette-<version>-play-release.apk
#   --installer               also installs it on the connected device (adb; APK only).
#                             With --play: only on an emulator (same applicationId
#                             ca.jasette: it would replace the full version and its
#                             data on a real phone), unless --forcer is also given.
# Gradle and its caches stay in ../.cache/gradle (GRADLE_USER_HOME).
set -euo pipefail
ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
CACHE="$PROJET/.cache"
export GRADLE_USER_HOME="$CACHE/gradle"

RELEASE=0
AAB=0
INSTALLER=0
PLAY=0
FORCER=0
for a in "$@"; do
    case "$a" in
        --release) RELEASE=1 ;;
        --aab) RELEASE=1; AAB=1 ;;
        --play) PLAY=1 ;;
        --installer) INSTALLER=1 ;;
        --forcer) FORCER=1 ;;
        *) echo "option inconnue : $a (--release, --aab, --play, --installer, --forcer)" >&2; exit 2 ;;
    esac
done

if [[ ! -f "$ICI/local.properties" ]]; then
    echo "sdk.dir=${ANDROID_HOME:-$HOME/Android/Sdk}" > "$ICI/local.properties"
fi
cd "$ICI"

if [[ $RELEASE == 1 ]]; then
    if [[ ! -f "$PROJET/signing/jasette-release.properties" ]]; then
        echo "Clé de signature absente : $PROJET/signing/jasette-release.properties" >&2
        exit 1
    fi
    VERSION="$(sed -n 's/^version = "\(.*\)"/\1/p' "$PROJET/Cargo.toml" | head -1)"
    if [[ $AAB == 1 ]]; then
        # The App Bundle is always the « play » variant (Google Play).
        ./gradlew --console=plain bundlePlayRelease
        mkdir -p "$CACHE/paquets"
        AAB_SORTIE="$CACHE/paquets/jasette-$VERSION.aab"
        cp app/build/outputs/bundle/playRelease/app-play-release.aab "$AAB_SORTIE"
        echo "AAB : $AAB_SORTIE"
        exit 0
    fi
    if [[ $PLAY == 1 ]]; then
        ./gradlew --console=plain assemblePlayRelease
        APK="$CACHE/jasette-$VERSION-play-release.apk"
        cp app/build/outputs/apk/play/release/app-play-release.apk "$APK"
    else
        ./gradlew --console=plain assembleCompletRelease
        APK="$CACHE/jasette-$VERSION-release.apk"
        cp app/build/outputs/apk/complet/release/app-complet-release.apk "$APK"
    fi
elif [[ $PLAY == 1 ]]; then
    ./gradlew --console=plain assemblePlayDebug
    APK="$CACHE/jasette-play-debug.apk"
    cp app/build/outputs/apk/play/debug/app-play-debug.apk "$APK"
else
    ./gradlew --console=plain assembleCompletDebug
    APK="$CACHE/jasette-debug.apk"
    cp app/build/outputs/apk/complet/debug/app-complet-debug.apk "$APK"
fi
echo "APK : $APK"
if [[ $INSTALLER == 1 ]]; then
    if [[ $PLAY == 1 && $FORCER == 0 && "$(adb shell getprop ro.kernel.qemu 2>/dev/null | tr -d '\r')" != "1" ]]; then
        echo "Variante play : installation refusée hors émulateur (même applicationId ca.jasette," >&2
        echo "elle remplacerait la version complète et ses données). --forcer pour passer outre." >&2
        exit 1
    fi
    adb install -r "$APK"
fi
