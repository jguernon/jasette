#!/usr/bin/env bash
# Jasette Android — builds the Go bridges for android/arm64.
#
# The bridges (../pont, ../pont-meta, ../pont-threads, ../pont-wa, ../pont-x, ../pont-telegram, ../pont-bluesky,
# ../pont-discord, ../pont-reddit, ../pont-tiktok, ../pont-linkedin, ../pont-slack, ../pont-groupme,
# ../pont-irc, ../pont-matrix, ../pont-mastodon, ../pont-xmpp, ../pont-zulip
# and ../pont-signal)
# are not modified: they are built
# as is into executables, named lib*.so and placed in
# ../.cache/android-jni/arm64-v8a/ (the app's jniLibs folder, see
# app/build.gradle.kts) so that Android installs them in nativeLibraryDir
# (the only place from which an app is allowed to launch an executable).
# Gradle runs this script before each build (« ponts » task).
#
# CGO is enabled with the NDK's clang: without cgo, Go's DNS resolver
# looks for /etc/resolv.conf, which doesn't exist on Android (golang/go#10714).
# With cgo, Go goes through bionic's getaddrinfo. SQLite stays pure Go.
#
# All Go caches stay in ../.cache (gomod, gocache, gopath).
#
# The Signal bridge links against libsignal_ffi.a (Rust), built separately and once
# by build-libsignal.sh (it takes a long time). If it is missing, the Signal bridge is
# not embedded (an old copy is removed): Signal stays absent from the app,
# without error.
set -euo pipefail
export GOEXPERIMENT=jsonv2

ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
CACHE="$PROJET/.cache"

SDK="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}"
if [[ -z "$SDK" ]]; then
    if [[ -f "$ICI/local.properties" ]]; then
        SDK="$(sed -n 's/^sdk\.dir=//p' "$ICI/local.properties")"
    fi
fi
[[ -n "$SDK" ]] || SDK="$HOME/Android/Sdk"
NDK="${ANDROID_NDK_HOME:-$(ls -d "$SDK"/ndk/* 2>/dev/null | sort -V | tail -1)}"
API=26
CC="$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin/aarch64-linux-android${API}-clang"
[[ -x "$CC" ]] || { echo "clang du NDK introuvable : $CC" >&2; exit 1; }

export GOMODCACHE="$CACHE/gomod" GOCACHE="$CACHE/gocache" GOPATH="$CACHE/gopath" GOTMPDIR="$CACHE/gotmp" TMPDIR="$CACHE/gotmp"
mkdir -p "$CACHE/gotmp"
export GOOS=android GOARCH=arm64 CGO_ENABLED=1 CC
SORTIE="$CACHE/android-jni/arm64-v8a"
mkdir -p "$SORTIE"

construire() { # <bridge folder> <.so name> [build tags]
    echo "→ $1 → $2${3:+ (tags $3)}"
    (cd "$PROJET/$1" && go build -trimpath ${3:+-tags "$3"} -ldflags="-s -w" -o "$SORTIE/$2" .)
}
construire pont libjasette-pont.so
construire pont-meta libjasette-meta.so
construire pont-ig libjasette-ig.so  # Instagram: its new protocol (instameow), as on desktop
construire pont-threads libjasette-threads.so
construire pont-wa libjasette-wa.so
construire pont-x libjasette-x.so
construire pont-telegram libjasette-telegram.so
construire pont-bluesky libjasette-bluesky.so
construire pont-discord libjasette-discord.so
construire pont-reddit libjasette-reddit.so
construire pont-tiktok libjasette-tiktok.so
construire pont-linkedin libjasette-linkedin.so
construire pont-slack libjasette-slack.so
construire pont-groupme libjasette-groupme.so
construire pont-irc libjasette-irc.so
construire pont-matrix libjasette-matrix.so goolm  # pure-Go olm (no libolm)
construire pont-mastodon libjasette-mastodon.so
construire pont-xmpp libjasette-xmpp.so
construire pont-zulip libjasette-zulip.so

LIBSIGNAL="$CACHE/libsignal-target/aarch64-linux-android/release"
if [[ -f "$LIBSIGNAL/libsignal_ffi.a" ]]; then
    # libsignalgo asks for -lstdc++, which the NDK's clang turns into -lc++, hence
    # libc++_shared.so: missing from the phone. Our own libc++.so (a linker
    # script), searched first, replaces it with static libc++.
    STL="$CACHE/android-stl"
    mkdir -p "$STL"
    echo 'INPUT(-lc++_static -lc++abi)' > "$STL/libc++.so"
    # In single quotes: the project path contains spaces.
    CGO_LDFLAGS="'-L$STL' '-L$LIBSIGNAL'" \
        construire pont-signal libjasette-signal.so
else
    echo "→ pont-signal : libsignal_ffi.a absente (lance build-libsignal.sh), Signal non embarqué"
    rm -f "$SORTIE/libjasette-signal.so"
fi
ls -lh "$SORTIE"
