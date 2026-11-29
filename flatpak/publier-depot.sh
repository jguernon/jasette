#!/usr/bin/env bash
# Builds the Flatpak from the manifest (the jasette commit it names, fetched
# from GitHub), signs it, and publishes Jasette's own Flatpak repository on
# jasette.net (not Flathub):
#
#   https://jasette.net/flatpak/repo/                 the OSTree repo (branch « stable »)
#   https://jasette.net/flatpak/jasette.flatpakref    « flatpak install --from » / one-click install
#   https://jasette.net/flatpak/jasette.flatpakrepo   adds the remote only
#   https://jasette.net/flatpak/jasette.gpg           the public signing key
#
#   flatpak/publier-depot.sh               build + export + sign + upload
#   flatpak/publier-depot.sh --sans-build  export the last build again + upload
#   flatpak/publier-depot.sh --local       build + export + sign, no upload
#
# Before running it: commit and push, and set the manifest's two jasette
# « commit: » lines to that commit (see README.md, « Every release »).
#
# Signing key: GNUPGHOME=~/.config/jasette-flatpak/gnupg (outside git, no
# passphrase), key JASETTE_CLE below. The public key is flatpak/jasette-flatpak.gpg.
#
# Everything big stays in .cache/:
#   .cache/flatpak-user          runtimes, SDK (FLATPAK_USER_DIR, shared with construire-local.sh)
#   .cache/flatpak-builder       flatpak-builder state (git mirrors, downloads, ccache)
#   .cache/flatpak-build-depot   the build directory
#   .cache/flatpak-repo-depot    unsigned build repo (flatpak-builder's export, with the .Debug ref)
#   .cache/flatpak-depot         the published repo (signed, no .Debug)
#
# The upload never deletes anything on the server (no rsync --delete): OSTree
# objects are immutable and named by their hash, so objects removed locally
# by --prune just stay on the server, unreferenced and harmless. Mutable files
# (summary*, config, refs/) are uploaded last, so a client never sees a
# summary that points to objects not uploaded yet.
set -euo pipefail

ICI="$(cd "$(dirname "$0")" && pwd)"
PROJET="$(dirname "$ICI")"
C="$PROJET/.cache"
ID=net.jasette.Jasette
BRANCHE=stable
ARCH="$(flatpak --default-arch)"
JASETTE_CLE=EF94C9F24353EDDE12790B7F97775E8C01F026CC
GPG_DIR="${JASETTE_GNUPGHOME:-$HOME/.config/jasette-flatpak/gnupg}"
HOTE=inmotion
DISTANT=jasette.net/flatpak # relative to the cPanel home, served at https://jasette.net/flatpak/
URL=https://jasette.net/flatpak
UA="Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/130 Safari/537.36"

export FLATPAK_USER_DIR="$C/flatpak-user"
BUILD="$C/flatpak-build-depot"
REPO_BUILD="$C/flatpak-repo-depot"
DEPOT="$C/flatpak-depot"
STAGE="$C/flatpak-depot-stage"

CONSTRUIRE=1 ENVOYER=1
case "${1:-}" in
	--sans-build) CONSTRUIRE=0 ;;
	--local) ENVOYER=0 ;;
	"") ;;
	*) echo "Usage: $0 [--sans-build|--local]" >&2; exit 2 ;;
esac

GPG=(--gpg-sign="$JASETTE_CLE" --gpg-homedir="$GPG_DIR")
GNUPGHOME="$GPG_DIR" gpg --list-secret-keys "$JASETTE_CLE" >/dev/null 2>&1 ||
	{ echo "❌ Signing key $JASETTE_CLE not found in $GPG_DIR" >&2; exit 1; }

# 1. Build (sources from the manifest: the pushed jasette commit).
if [[ $CONSTRUIRE == 1 ]]; then
	if ! git -C "$PROJET" merge-base --is-ancestor "$(grep -m1 -A2 'github.com/jguernon/jasette' "$ICI/$ID.yml" | sed -n 's/.*commit: *//p')" origin/main 2>/dev/null; then
		echo "⚠️  The manifest's jasette commit is not on origin/main (push first?)" >&2
	fi
	mkdir -p "$FLATPAK_USER_DIR"
	flatpak remote-add --user --if-not-exists flathub https://dl.flathub.org/repo/flathub.flatpakrepo
	flatpak-builder --user --install-deps-from=flathub --force-clean --ccache \
		--state-dir="$C/flatpak-builder" --repo="$REPO_BUILD" --default-branch="$BRANCHE" \
		"$BUILD" "$ICI/$ID.yml"
fi

# 2. Copy the app and its translations (not the .Debug ref) into the
#    published repo, as new commits signed with Jasette's key.
if [[ ! -d "$DEPOT/objects" ]]; then
	ostree init --mode=archive-z2 --repo="$DEPOT"
fi
REFS=("app/$ID/$ARCH/$BRANCHE")
ostree --repo="$REPO_BUILD" refs | grep -qx "runtime/$ID.Locale/$ARCH/$BRANCHE" && REFS+=("runtime/$ID.Locale/$ARCH/$BRANCHE")
VERSION="$(sed -n 's/^version *= *"\(.*\)"/\1/p' "$PROJET/Cargo.toml" | head -1)"
flatpak build-commit-from --no-update-summary "${GPG[@]}" --src-repo="$REPO_BUILD" \
	--subject="Jasette $VERSION" "$DEPOT" "${REFS[@]}"

# 3. Summary, AppStream branches, static deltas, pruning (3 commits kept per ref).
flatpak build-update-repo "${GPG[@]}" --gpg-import="$ICI/jasette-flatpak.gpg" \
	--title="Jasette" --comment="Jasette, toutes tes messageries / all your messengers" \
	--homepage=https://jasette.net/ --icon="$URL/jasette.png" \
	--default-branch="$BRANCHE" --generate-static-deltas --prune --prune-depth=3 "$DEPOT"

# 4. The small files next to the repo.
rm -rf "$STAGE"
mkdir -p "$STAGE/repo/refs"
CLE_B64="$(base64 -w0 "$ICI/jasette-flatpak.gpg")"
cat >"$STAGE/jasette.flatpakref" <<EOF
[Flatpak Ref]
Name=$ID
Branch=$BRANCHE
Title=Jasette
Url=$URL/repo/
SuggestRemoteName=jasette
Homepage=https://jasette.net/
Icon=$URL/jasette.png
RuntimeRepo=https://dl.flathub.org/repo/flathub.flatpakrepo
IsRuntime=false
GPGKey=$CLE_B64
EOF
cat >"$STAGE/jasette.flatpakrepo" <<EOF
[Flatpak Repo]
Title=Jasette
Url=$URL/repo/
Homepage=https://jasette.net/
Comment=Jasette, toutes tes messageries / all your messengers
Icon=$URL/jasette.png
DefaultBranch=$BRANCHE
GPGKey=$CLE_B64
EOF
cp "$ICI/jasette-flatpak.gpg" "$STAGE/jasette.gpg"
cp "$PROJET/assets/png/jasette-128.png" "$STAGE/jasette.png"
# Content types for Flatpak's files; the repo's mutable files are never cached.
cat >"$STAGE/.htaccess" <<'EOF'
# Written by Jasette's flatpak/publier-depot.sh
AddType application/vnd.flatpak.ref .flatpakref
AddType application/vnd.flatpak.repo .flatpakrepo
AddType application/pgp-keys .gpg
<IfModule mod_headers.c>
  <FilesMatch "\.(flatpakref|flatpakrepo)$">
    Header set Cache-Control "no-cache"
  </FilesMatch>
</IfModule>
EOF
cat >"$STAGE/repo/.htaccess" <<'EOF'
# Written by Jasette's flatpak/publier-depot.sh: OSTree's mutable files.
<IfModule mod_headers.c>
  <FilesMatch "^(summary|summary\.sig|summary\.idx|summary\.idx\.sig|config|.*\.index)$">
    Header set Cache-Control "no-cache"
  </FilesMatch>
</IfModule>
EOF
cat >"$STAGE/repo/refs/.htaccess" <<'EOF'
# Written by Jasette's flatpak/publier-depot.sh: refs move with every publish.
<IfModule mod_headers.c>
  Header set Cache-Control "no-cache"
</IfModule>
EOF

if [[ $ENVOYER == 0 ]]; then
	echo "✅ Signed repo ready in $DEPOT (not uploaded)"
	exit 0
fi

# 5. Upload: immutable content first, then the mutable files, summary last.
#    Never --delete (see above).
RS=(rsync -rltz --chmod=D755,F644)
ssh "$HOTE" "mkdir -p ~/$DISTANT/repo"
"${RS[@]}" "$STAGE/" "$HOTE:$DISTANT/"
for d in objects deltas summaries delta-indexes; do
	[[ -d "$DEPOT/$d" ]] && "${RS[@]}" "$DEPOT/$d" "$HOTE:$DISTANT/repo/"
done
"${RS[@]}" --exclude='summary*' --exclude=objects/ --exclude=deltas/ --exclude=summaries/ \
	--exclude=delta-indexes/ --exclude=tmp/ --exclude=state/ --exclude=extensions/ "$DEPOT/" "$HOTE:$DISTANT/repo/"
"${RS[@]}" --include='summary*' --exclude='*' "$DEPOT/" "$HOTE:$DISTANT/repo/"

# 6. Purge NGINX's cache for everything that changes with a publish.
CHEMINS=(/flatpak/jasette.flatpakref /flatpak/jasette.flatpakrepo /flatpak/jasette.gpg /flatpak/jasette.png
	/flatpak/repo/config /flatpak/repo/summary /flatpak/repo/summary.sig /flatpak/repo/summary.idx /flatpak/repo/summary.idx.sig)
while read -r ref; do
	CHEMINS+=("/flatpak/repo/refs/heads/$ref")
done < <(ostree --repo="$DEPOT" refs)
for f in "$DEPOT"/delta-indexes/*/*.index; do
	[[ -e $f ]] && CHEMINS+=("/flatpak/repo/${f#"$DEPOT/"}")
done
ssh "$HOTE" bash -s -- "${CHEMINS[@]}" <<EOF
for p in "\$@"; do
  for s in http https; do ngxutil --purge "\$s://jasette.net\$p" >/dev/null 2>&1 || true; done
  for ae in "" "gzip" "gzip, deflate" "gzip, deflate, br" "gzip, deflate, br, zstd" "identity"; do
    curl -sk -o /dev/null -A "$UA" -H "Accept-Encoding: \$ae" --resolve jasette.net:443:127.0.0.1 "https://jasette.net/purge\$p" || true
  done
done
EOF
rm -rf "$STAGE"

# 7. Quick check from outside.
TYPE="$(curl -sI -A "$UA" "$URL/jasette.flatpakref" | tr -d '\r' | sed -n 's/^[Cc]ontent-[Tt]ype: *//p')"
echo "jasette.flatpakref: $TYPE"
curl -sf -A "$UA" -o /dev/null "$URL/repo/summary" && curl -sf -A "$UA" -o /dev/null "$URL/repo/summary.sig" ||
	{ echo "❌ $URL/repo/summary(.sig) unreachable" >&2; exit 1; }
echo "✅ Published: $URL/jasette.flatpakref (Jasette $VERSION, branch $BRANCHE)"
