#!/usr/bin/env bash
# Jasette Android — builds libsignal-ffi (Rust) for aarch64-linux-android.
#
# The Signal bridge (../pont-signal) needs libsignal_ffi.a to link.
# This script builds it with the NDK, once: the build is long, and
# build-ponts.sh (run by Gradle) only checks whether it exists. Without
# it, the Signal bridge is not embedded and Signal stays absent from the app.
#
# The libsignal sources (.cache/libsignal, the version requested by
# signalmeow) and protoc (.cache/protoc) come from ../pont-signal/build.sh.
# Everything stays in ../.cache:
#   .cache/libsignal-target/aarch64-linux-android/release/libsignal_ffi.a
#   .cache/cargo-home (cargo registry)
set -euo pipefail

ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
C="$PROJET/.cache"

SDK="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}"
if [[ -z "$SDK" && -f "$ICI/local.properties" ]]; then
    SDK="$(sed -n 's/^sdk\.dir=//p' "$ICI/local.properties")"
fi
[[ -n "$SDK" ]] || SDK="$HOME/Android/Sdk"
NDK="${ANDROID_NDK_HOME:-$(ls -d "$SDK"/ndk/* 2>/dev/null | sort -V | tail -1)}"
API=26
BIN="$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin"
[[ -x "$BIN/aarch64-linux-android${API}-clang" ]] || { echo "clang du NDK introuvable dans $BIN" >&2; exit 1; }
[[ -d "$C/libsignal" ]] || { echo "Sources de libsignal absentes : lance d'abord ../pont-signal/build.sh" >&2; exit 1; }
[[ -x "$C/protoc/bin/protoc" ]] || { echo "protoc absent : lance d'abord ../pont-signal/build.sh" >&2; exit 1; }

mkdir -p "$C/gotmp"
# bindgen (boring-sys) refuses the Android target without an API level: we
# give it one with BINDGEN_EXTRA_CLANG_ARGS.
cd "$C/libsignal"
# RUSTUP_TOOLCHAIN=stable: the toolchain already installed (with the
# aarch64-linux-android target), not the one pinned by libsignal.
env \
    PATH="$C/protoc/bin:$HOME/.cargo/bin:$PATH" \
    PROTOC="$C/protoc/bin/protoc" \
    CARGO_HOME="$C/cargo-home" \
    CARGO_TARGET_DIR="$C/libsignal-target" \
    TMPDIR="$C/gotmp" \
    RUSTUP_TOOLCHAIN=stable \
    RUSTC_WRAPPER="" \
    ANDROID_NDK_HOME="$NDK" ANDROID_NDK_ROOT="$NDK" ANDROID_NDK="$NDK" \
    CC_aarch64_linux_android="$BIN/aarch64-linux-android${API}-clang" \
    CXX_aarch64_linux_android="$BIN/aarch64-linux-android${API}-clang++" \
    AR_aarch64_linux_android="$BIN/llvm-ar" \
    RANLIB_aarch64_linux_android="$BIN/llvm-ranlib" \
    BINDGEN_EXTRA_CLANG_ARGS_aarch64_linux_android="--target=aarch64-linux-android${API} --sysroot=$BIN/../sysroot" \
    CARGO_TARGET_AARCH64_LINUX_ANDROID_LINKER="$BIN/aarch64-linux-android${API}-clang" \
    cargo build -p libsignal-ffi --profile=release --target aarch64-linux-android

ls -lh "$C/libsignal-target/aarch64-linux-android/release/libsignal_ffi.a"
