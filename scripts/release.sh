#!/usr/bin/env bash
set -euo pipefail

goreleaser_min_version=2.19.0
repo=AgentFeedback/agentfeedback
origin_re='github\.com[:/]AgentFeedback/agentfeedback(\.git)?/?$'
install_sh=skills/agentfeedback/scripts/install.sh
image=ghcr.io/agentfeedback/agentfeedback

die() { echo "release: $*" >&2; exit 1; }
sha256() { if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1; }
archives() {
    for os in darwin linux windows; do
        for arch in amd64 arm64; do
            ext=tar.gz
            if [ "$os" = windows ]; then ext=zip; fi
            echo "agentfeedback_$1_${os}_${arch}.$ext"
        done
    done | sort
}
# docs/implementation-rules/scripts.md#releasesh
check_sums() {
    local dir=$1 v=$2 want name
    want=$( { for name in $(archives "$v"); do echo "$(sha256 "$dir/$name")  $name"; done; echo "$(sha256 "$install_sh")  install.sh"; } | sort)
    [ "$(sort "$dir/SHA256SUMS")" = "$want" ] ||
        die "$dir/SHA256SUMS does not list exactly the six archives and install.sh with their checksums"
}
# docs/implementation-rules/scripts.md#releasesh
smoke="" smoke_version=""
remove_smoke() {
    local arch
    if [ -n "$smoke" ]; then docker rm -fv "$smoke" >/dev/null 2>&1 || true; smoke=""; fi
    if [ -n "$smoke_version" ]; then
        for arch in amd64 arm64; do
            docker image rm "$image:$smoke_version-$arch" "$image:$sha-$arch" >/dev/null 2>&1 || true
        done
        smoke_version=""
    fi
}
image_smoke() {
    local v=$1 arch ref out port
    for arch in amd64 arm64; do
        ref="$image:$v-$arch"
        out=$(docker run --rm --pull never --platform "linux/$arch" "$ref" version) ||
            die "$ref does not run on linux/$arch (on a machine of the other architecture this needs QEMU emulation, docs/releases.md)"
        [[ $out == "agentfeedback $v "* ]] || die "$ref prints '$out', expected version $v"
        smoke=agentfeedback-release-smoke-$$
        docker run -d --pull never --name "$smoke" --platform "linux/$arch" -e API_KEY=release-smoke-key -p 127.0.0.1::8080 "$ref" >/dev/null
        if ! port=$(docker port "$smoke" 8080/tcp | head -n1) || [ -z "$port" ] ||
            ! curl -fs -o /dev/null --retry 20 --retry-all-errors --retry-delay 1 --max-time 5 "http://127.0.0.1:${port##*:}/ready"; then
            docker logs "$smoke" >&2 || true
            die "$ref started with no arguments does not answer /ready"
        fi
        docker rm -fv "$smoke" >/dev/null
        smoke=""
    done
}

check=false
if [ "${1:-}" = --check ]; then check=true; shift; fi
[ $# -eq 3 ] || die "usage: release.sh [--check] <vX.Y.Z|vX.Y.Z-rc.N> <title> <notes.md>"
tag=$1 title=$2 notes=$3

[[ $tag =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.(0|[1-9][0-9]*))?$ ]] ||
    die "expected a tag vX.Y.Z or vX.Y.Z-rc.N, got '$tag'"
tag_major=${BASH_REMATCH[1]}
version=${tag#v}
root=$(git rev-parse --show-toplevel 2>/dev/null) || die "run from inside the repository checkout"
# docs/releases.md#tags
module_major=$(awk '$1 == "module" { gsub(/["\r]/, "", $2); n = split($2, p, "/"); if (p[n] ~ /^v[0-9]+$/) print substr(p[n], 2) }' "$root/go.mod")
if [ -n "$module_major" ]; then
    [ "$tag_major" = "$module_major" ] ||
        die "tag $tag is major version $tag_major but go.mod's module path is major version $module_major; a new major first changes the module path's suffix and every import path, then tags"
elif [ "$tag_major" != 0 ] && [ "$tag_major" != 1 ]; then
    die "tag $tag is major version $tag_major but go.mod's module path has no /v$tag_major suffix; add it to the module path and every import path first, then tag"
fi
# docs/implementation-rules/scripts.md#releasesh
flake_version=$(sed -n 's/^[[:space:]]*version = "\([^"]*\)";$/\1/p' "$root/flake.nix")
[ "$flake_version" = "$version" ] ||
    die "flake.nix version is '$flake_version', expected '$version'; update it before releasing"
prerelease=false
if [[ $tag == *-rc.* ]]; then prerelease=true; fi
[ -n "${title//[[:space:]]/}" ] || die "a release title is required"
[[ ! $title =~ ^[[:space:]]*v[0-9]+\.[0-9]+\.[0-9]+ ]] ||
    die "pass the release title without a version prefix; the tag is added automatically"
[[ $title != *$'\n'* && $title != *$'\r'* ]] || die "the release title must be one line"
if [ ! -f "$notes" ] || ! grep -q '[^[:space:]]' "$notes"; then die "the notes file '$notes' is missing or empty"; fi
notes=$(cd "$(dirname "$notes")" && pwd)/$(basename "$notes")

cd "$root"

for tool in git gh goreleaser just python3 curl; do
    command -v "$tool" >/dev/null || die "$tool is not on PATH; docs/releases.md lists the tools"
done
docker buildx version >/dev/null || die "docker with buildx is required for the images and the playbook gate"
# docs/implementation-rules/scripts.md#releasesh
docker login ghcr.io </dev/null >/dev/null 2>&1 ||
    die "docker has no working login for ghcr.io; run docker login ghcr.io with a token that can write packages (docs/releases.md#registry-login has the commands)"
have=$(goreleaser --version | awk '$1 == "GitVersion:" { print $2 }')
# docs/releases.md#versioning-and-publication
IFS=. read -r min_major min_minor min_patch <<< "$goreleaser_min_version"
if ! [[ $have =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] ||
    ! (( BASH_REMATCH[1] == min_major &&
         (BASH_REMATCH[2] > min_minor ||
          (BASH_REMATCH[2] == min_minor && BASH_REMATCH[3] >= min_patch)) )); then
    die "GoReleaser must be stable ${min_major}.x >= $goreleaser_min_version, found '${have:-unknown}'"
fi
echo "release: using GoReleaser $have (use this exact version to reproduce the archives)"
[ -f "$install_sh" ] || die "$install_sh is missing; every release publishes it as an asset"

# docs/implementation-rules/scripts.md#releasesh
origin_url=$(git remote get-url origin)
shopt -s nocasematch
[[ $origin_url =~ $origin_re ]] || die "origin is $origin_url, not github.com/$repo"
shopt -u nocasematch
[ -z "$(git status --porcelain)" ] || die "commit all changes before releasing"
[ "$(git branch --show-current)" = main ] || die "release from main"
sha=$(git rev-parse HEAD)
remote_main=$(git ls-remote origin refs/heads/main | cut -f1)
[ "$remote_main" = "$sha" ] || die "push this exact commit to origin/main before releasing"
# docs/implementation-rules/scripts.md#releasesh
remote_tag=$(git ls-remote origin "refs/tags/$tag")
if git rev-parse -q --verify "refs/tags/$tag" >/dev/null || [ -n "$remote_tag" ]; then
    die "tag $tag already exists; never replace a published version"
fi
# docs/implementation-rules/scripts.md#releasesh
[ "$(gh api "repos/$repo" --jq .permissions.push)" = true ] ||
    die "gh is authenticated as $(gh api user --jq .login), which cannot push to $repo"
if [ "$prerelease" = false ]; then
    [ "$(gh api repos/AgentFeedback/homebrew-tap --jq .permissions.push)" = true ] ||
        die "gh cannot push to AgentFeedback/homebrew-tap; stable releases publish the Homebrew cask"
fi

# docs/implementation-rules/scripts.md#releasesh
GOTOOLCHAIN=$(awk '$1 == "toolchain" { print $2 }' go.mod)
[ -n "$GOTOOLCHAIN" ] || die "go.mod has no toolchain line"
export GOTOOLCHAIN GORELEASER_CURRENT_TAG=$tag RELEASE_TITLE=$title
goreleaser check

# docs/implementation-rules/scripts.md#releasesh
just ci-full
[ -z "$(git status --porcelain)" ] || die "just ci-full left changes in the tree"

if [ "$check" = true ]; then
    trap remove_smoke EXIT
    smoke_version=$version-snapshot
    goreleaser release --snapshot --clean
    check_sums dist/release "$version-snapshot"
    python3 scripts/check-homebrew.py --cask dist/release/homebrew/Casks/agentfeedback.rb \
        --sums dist/release/SHA256SUMS --tag "$tag" --version "$version-snapshot"
    image_smoke "$version-snapshot"
    remove_smoke
    echo "release: ready to publish $tag at $sha"
    exit 0
fi

token=$(gh auth token) || die "gh has no token to give GoReleaser; run gh auth login"
[ -n "$token" ] || die "gh has no token to give GoReleaser; run gh auth login"

work=$(mktemp -d)
tag_created=false tag_pushed=false
finish() {
    local status=$?
    remove_smoke
    rm -rf "$work"
    if [ "$tag_created" = true ] && [ "$tag_pushed" = false ]; then git tag -d "$tag" >/dev/null 2>&1 || true; fi
    if [ "$status" -ne 0 ] && [ "$tag_pushed" = true ]; then
        echo "release: $tag is public but the release did not finish; follow docs/releases.md#recovery and never move the tag" >&2
    fi
}
trap finish EXIT

# docs/releases.md#cutting-a-release
git tag -a "$tag" "$sha" -m "$tag: $title"
tag_created=true
goreleaser release --clean --skip=publish --release-notes "$notes"
check_sums dist/release "$version"
python3 scripts/check-homebrew.py --cask dist/release/homebrew/Casks/agentfeedback.rb \
    --sums dist/release/SHA256SUMS --tag "$tag"
if [ "$prerelease" = false ]; then
    cp dist/release/homebrew/Casks/agentfeedback.rb "$work/agentfeedback.local.rb"
fi
cp dist/release/SHA256SUMS "$work/SHA256SUMS.local"
# docs/releases.md#cutting-a-release
just playbooks "$tag" dist/release
# docs/releases.md#cutting-a-release
smoke_version=$version-snapshot
goreleaser release --snapshot --clean
image_smoke "$version-snapshot"
remove_smoke

# docs/implementation-rules/scripts.md#releasesh
if [ "$prerelease" = false ]; then
    gh api repos/AgentFeedback/homebrew-tap/contents/Casks/agentfeedback.rb \
        -H 'Accept: application/vnd.github.raw+json' > "$work/agentfeedback.previous.rb" ||
        die "cannot read the stable Homebrew cask before publishing"
    python3 scripts/check-homebrew.py --cask "$work/agentfeedback.local.rb" \
        --sums "$work/SHA256SUMS.local" --tag "$tag" --previous-cask "$work/agentfeedback.previous.rb"
fi

git push --force-with-lease="refs/tags/$tag:" origin "refs/tags/$tag"
tag_pushed=true
GITHUB_TOKEN=$token goreleaser release --clean --release-notes "$notes"

# docs/releases.md#cutting-a-release
state=$(gh release view "$tag" --repo "$repo" --json tagName,isDraft,isPrerelease --jq '"\(.tagName) \(.isDraft) \(.isPrerelease)"')
[ "$state" = "$tag false $prerelease" ] ||
    die "release verification failed (tag draft prerelease: $state); inspect GitHub without moving the tag"
[ "$(gh release view "$tag" --repo "$repo" --json name --jq .name)" = "$tag — $title" ] ||
    die "the published release title differs from the requested title"
[ "$(gh release view "$tag" --repo "$repo" --json body --jq .body)" = "$(cat "$notes")" ] ||
    die "the published release notes differ from $notes"
latest=$(gh api "repos/$repo/releases/latest" --jq .tag_name 2>/dev/null) || latest="(none)"
if [ "$prerelease" = true ] && [ "$latest" = "$tag" ]; then die "pre-release $tag is marked latest; unmark it on GitHub"; fi
if [ "$prerelease" = false ] && [ "$latest" != "$tag" ]; then die "$tag is not marked latest (latest is $latest)"; fi
actual=$(gh release view "$tag" --repo "$repo" --json assets --jq '.assets[].name' | sort)
[ "$actual" = "$( (archives "$version"; echo SHA256SUMS; echo install.sh) | sort)" ] ||
    die "release assets differ from the expected set; got: $(echo "$actual" | tr '\n' ' ')"
gh release download "$tag" --repo "$repo" --dir "$work/download" --pattern 'agentfeedback_*' --pattern SHA256SUMS --pattern install.sh
cmp -s "$work/SHA256SUMS.local" "$work/download/SHA256SUMS" ||
    die "the published SHA256SUMS differs from the local build's"
cmp -s "$install_sh" "$work/download/install.sh" || die "the published install.sh differs from $install_sh"
check_sums "$work/download" "$version"
if [ "$prerelease" = false ]; then
    gh api repos/AgentFeedback/homebrew-tap/contents/Casks/agentfeedback.rb \
        -H 'Accept: application/vnd.github.raw+json' > "$work/agentfeedback.rb" ||
        die "cannot read the published Homebrew cask; follow docs/releases.md#homebrew-publishing"
    cmp -s dist/release/homebrew/Casks/agentfeedback.rb "$work/agentfeedback.rb" ||
        die "published Homebrew cask differs from the generated cask"
    python3 scripts/check-homebrew.py --cask "$work/agentfeedback.rb" \
        --sums "$work/download/SHA256SUMS" --tag "$tag"
fi

# docs/releases.md#cutting-a-release
image_digest() { docker buildx imagetools inspect "$image:$1" --format '{{.Manifest.Digest}}'; }
digest=$(image_digest "$version") || die "image $image:$version is missing on GHCR"
[ "$(image_digest "$sha")" = "$digest" ] || die "image tag $sha does not match $version"
if [ "$prerelease" = false ] && [ "$(image_digest latest)" != "$digest" ]; then die "image tag latest does not match $version"; fi
if [ "$prerelease" = true ] && [ "$(image_digest latest 2>/dev/null || true)" = "$digest" ]; then die "pre-release image $version is tagged latest"; fi
platforms=$(docker buildx imagetools inspect "$image:$version" --format '{{range .Manifest.Manifests}}{{.Platform.OS}}/{{.Platform.Architecture}} {{end}}' |
    tr ' ' '\n' | grep -v '^unknown/' | grep . | sort | tr '\n' ' ')
[ "$platforms" = "linux/amd64 linux/arm64 " ] || die "image $image:$version holds '$platforms', expected linux/amd64 and linux/arm64"
for arch in amd64 arm64; do
    out=$(docker run --rm --pull always --platform "linux/$arch" "$image:$version" version) || die "image $image:$version does not run on linux/$arch"
    [[ $out == "agentfeedback $version "* ]] || die "image $image:$version on linux/$arch prints '$out'"
done

gh release view "$tag" --repo "$repo" --json url --jq .url
