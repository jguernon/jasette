#!/bin/sh
set -eu
cd "$(dirname "$0")"
npm ci --no-bin-links --ignore-scripts --no-audit --no-fund
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
ref=42c75eb13f24630d1b689629502d4320c4219cdb
while read -r hash name; do
  curl --fail --silent --show-error "https://raw.githubusercontent.com/RongleCat/grok-bot-sdk/$ref/$name" -o "$tmp/$name"
done < sdk.sha256
(cd "$tmp" && sha256sum -c -) < sdk.sha256
mkdir -p sdk
cp "$tmp"/* sdk/
cp ../connexion/jasette-connexion-dots.py ./jasette-connexion-dots.py
