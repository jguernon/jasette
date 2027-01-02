#!/bin/sh
# Builds the Signal bridge: libsignal-ffi (Rust), then jasette-signal (Go + cgo).
#
# Everything stays in <project>/.cache/ (never ~/.cache or /tmp):
#   .cache/libsignal/          libsignal sources (the version that signalmeow requires)
#   .cache/libsignal-target/   Rust build (CARGO_TARGET_DIR)
#   .cache/cargo-home/         cargo registry (CARGO_HOME)
#   .cache/protoc/             protoc (libsignal needs it to compile)
#   .cache/staticlibs/         libstdc++.a, for a binary without libstdc++.so
#   .cache/gomod, gocache, gopath, gotmp: Go
#   .cache/bin/jasette-signal  the binary
#
# The binary only depends on glibc (libc, libm): it can be copied alone to another
# Linux x86_64 machine (with a glibc at least as recent).
set -eu
export GOEXPERIMENT=jsonv2

ICI=$(cd "$(dirname "$0")" && pwd)
PROJET=$(dirname "$ICI")
C="$PROJET/.cache"
mkdir -p "$C/bin" "$C/gotmp" "$C/staticlibs"

export GOMODCACHE="$C/gomod" GOCACHE="$C/gocache" GOPATH="$C/gopath"
export GOTMPDIR="$C/gotmp" TMPDIR="$C/gotmp" GOFLAGS=-modcacherw GOTOOLCHAIN=local

# The libsignal version that signalmeow requires (pkg/libsignalgo/signalversion).
(cd "$ICI" && go mod download go.mau.fi/mautrix-signal)
SIGNAL_MOD=$(cd "$ICI" && go list -m -f '{{.Dir}}' go.mau.fi/mautrix-signal)
VERSION=$(sed -n 's/^const Version = "\(.*\)"/\1/p' "$SIGNAL_MOD/pkg/libsignalgo/signalversion/version.go")
echo "libsignal $VERSION"

# protoc: official binary, kept in the project.
if [ ! -x "$C/protoc/bin/protoc" ]; then
	mkdir -p "$C/protoc"
	curl -sSL -o "$C/protoc/protoc.zip" https://github.com/protocolbuffers/protobuf/releases/download/v29.3/protoc-29.3-linux-x86_64.zip
	(cd "$C/protoc" && unzip -qo protoc.zip && rm protoc.zip)
fi

# The libsignal sources, at the right tag.
if [ ! -d "$C/libsignal/.git" ]; then
	git clone --depth 1 --branch "$VERSION" https://github.com/signalapp/libsignal.git "$C/libsignal"
elif [ "$(git -C "$C/libsignal" describe --tags 2>/dev/null)" != "$VERSION" ]; then
	git -C "$C/libsignal" fetch --depth 1 origin tag "$VERSION"
	git -C "$C/libsignal" checkout -q "$VERSION"
fi

# libsignal-ffi, like mautrix-signal's build-rust.sh (static library).
# RUSTUP_TOOLCHAIN=stable: the stable toolchain already installed, instead of the one
# pinned by libsignal (rust-toolchain), so nothing more gets downloaded.
(
	cd "$C/libsignal"
	PATH="$C/protoc/bin:$HOME/.cargo/bin:$PATH" \
	PROTOC="$C/protoc/bin/protoc" \
	CARGO_HOME="$C/cargo-home" \
	CARGO_TARGET_DIR="$C/libsignal-target" \
	RUSTUP_TOOLCHAIN=stable \
	RUSTFLAGS="-Ctarget-feature=-crt-static" \
	RUSTC_WRAPPER="" \
	cargo build -p libsignal-ffi --profile=release
)

# Static libstdc++: a folder where the linker finds the .a before the .so.
ln -sf "$(g++ -print-file-name=libstdc++.a)" "$C/staticlibs/libstdc++.a"

cd "$ICI"
python3 appels_overlay.py "$SIGNAL_MOD" "$C/signal-rtc"
CGO_ENABLED=1 \
LIBRARY_PATH="$C/libsignal-target/release" \
CGO_LDFLAGS="'-L$C/staticlibs'" \
go build -modfile="$C/signal-rtc/calls.mod" -trimpath -ldflags '-s -w -extldflags=-static-libgcc' -o "$C/bin/jasette-signal" .

ls -la "$C/bin/jasette-signal"
