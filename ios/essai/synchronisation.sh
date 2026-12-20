#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
dossier="$(mktemp -d)"
trap 'rm -rf "$dossier"' EXIT
swiftc ios/Jasette/{Modeles,Citation,ResultatMessage,Protocole/ObjetJSON}.swift ios/essai/Synchronisation.swift -o "$dossier/essai"
"$dossier/essai" essais/synchronisation.json
