#!/usr/bin/env bash
# Jasette — builds the Matrix bridge (jasette-matrix).
#
# The « goolm » tag is required: mautrix's end-to-end encryption then uses
# its pure-Go Olm implementation (no cgo, no libolm). Without it the build
# stops on purpose (exige_goolm.go). Packagers: add « -tags goolm » to the
# go build line of this bridge (desktop, Android, flatpak, snap, Windows,
# macOS).
#
# Usage: pont-matrix/build.sh [output]   (default: ../.cache/bin/jasette-matrix)
# GOOS / GOARCH / CGO_ENABLED are taken from the environment.
set -euo pipefail
export GOEXPERIMENT=jsonv2
ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
CACHE="$PROJET/.cache"
export GOMODCACHE="${GOMODCACHE:-$CACHE/gomod}" GOCACHE="${GOCACHE:-$CACHE/gocache}" GOPATH="${GOPATH:-$CACHE/gopath}"
SORTIE="${1:-$CACHE/bin/jasette-matrix}"
mkdir -p "$(dirname "$SORTIE")"
cd "$ICI"
go build -tags goolm -trimpath -ldflags="-s -w" -o "$SORTIE" .
echo "→ $SORTIE"
