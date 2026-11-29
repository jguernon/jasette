#!/usr/bin/env bash
# Builds the Flatpak locally from the working tree (uncommitted changes included),
# exactly like Flathub would (no network during the build steps), then lints it.
#
#   flatpak/construire-local.sh            build + lint + install (user, in .cache)
#   flatpak/construire-local.sh --lint     lint only (manifest and the last build's repo)
#
# The manifest's two « jasette » git sources are swapped for the project folder
# (type: dir) in a copy under .cache/flatpak-test/. Everything big stays in .cache/:
#   .cache/flatpak-user      FLATPAK_USER_DIR: flathub remote, runtimes, SDK, the test install
#   .cache/flatpak-builder   flatpak-builder state (downloads, ccache, build dirs)
#   .cache/flatpak-build     the build directory
#   .cache/flatpak-repo      the OSTree repo (for « flatpak-builder-lint repo »)
# Run the test install afterwards with:
#   FLATPAK_USER_DIR="$PWD/.cache/flatpak-user" flatpak run --user net.jasette.Jasette
set -euo pipefail

ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
C="$PROJET/.cache"
export FLATPAK_USER_DIR="$C/flatpak-user"
TEST="$C/flatpak-test"
ID=net.jasette.Jasette
LINT=(flatpak run --user --command=flatpak-builder-lint org.flatpak.Builder)

mkdir -p "$FLATPAK_USER_DIR" "$TEST"
flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
flatpak install --user -y --noninteractive flathub org.flatpak.Builder

lint() {
	echo "== flatpak-builder-lint manifest"
	"${LINT[@]}" manifest "$ICI/$ID.yml" || true
	if [[ -d "$C/flatpak-repo" ]]; then
		echo "== flatpak-builder-lint repo"
		"${LINT[@]}" repo "$C/flatpak-repo" || true
	fi
}
if [[ "${1:-}" == "--lint" ]]; then
	lint
	exit 0
fi

# The test manifest: same as the real one, the project folder as the source.
rm -rf "$TEST/go" "$TEST/node"
cp -r "$ICI/go" "$TEST/go"
cp -r "$ICI/node" "$TEST/node"
cp "$ICI/cargo-sources.json" "$ICI/libsignal-cargo-sources.json" "$TEST/"
python3 -I - "$ICI/$ID.yml" "$TEST/$ID.yml" "$PROJET" <<'PY'
import sys
src, dst, projet = sys.argv[1:]
lignes = open(src, encoding="utf-8").read().split("\n")
sortie, i, n = [], 0, 0
while i < len(lignes):
    l = lignes[i]
    if l.strip() == "- type: git" and "github.com/jguernon/jasette" in lignes[i + 1]:
        retrait = l[: len(l) - len(l.lstrip())]
        sortie += [
            f"{retrait}- type: dir",
            f"{retrait}  path: {projet}",
            f"{retrait}  skip: [.cache, .git, target, android, ios, macos, signing]",
        ]
        i += 3  # « - type: git », url, commit
        n += 1
        continue
    sortie.append(l)
    i += 1
assert n == 2, f"{n} jasette git sources replaced, expected 2"
open(dst, "w", encoding="utf-8").write("\n".join(sortie))
PY

# Runtimes and SDK extensions from flathub into the .cache user installation;
# then a build without network access (the default: no --share=network).
# Screenshots are mirrored and the AppStream URLs made absolute, as on Flathub's
# builders (otherwise « flatpak-builder-lint repo » reports
# appstream-external-screenshot-url and appstream-remote-icon-not-mirrored).
flatpak-builder --user --install-deps-from=flathub --force-clean --ccache \
	--mirror-screenshots-url=https://dl.flathub.org/media/ --compose-url-policy=full \
	--state-dir="$C/flatpak-builder" --repo="$C/flatpak-repo" \
	--install "$C/flatpak-build" "$TEST/$ID.yml"

lint
