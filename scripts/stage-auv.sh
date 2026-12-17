#!/bin/sh
# Match the local invoke protocol in infrastructure/computer/auv.go.
set -eu
dest=apps/desktop/resources/darwin-arm64
release=https://github.com/moeru-ai/auv/releases/download/v0.0.44
archive_sha=3d858778395c356e57c3eb1ddac1efcf334c09fad8ac6475d1054880c5c25885
binary_sha=ae932a13b4e213c730ede9880a90d411880069034b074a4530066d1dc99dc746
license_sha=c71d239df91726fc519c6eb72d318ec65820627232b2f796219e87dcf35d0ab4

verify() {
  printf '%s  %s\n' "$1" "$2" | shasum -a 256 -c -
}

if [ -x "$dest/auv" ] && [ -f "$dest/auv-LICENSE" ] &&
   verify "$binary_sha" "$dest/auv" >/dev/null 2>&1 &&
   verify "$license_sha" "$dest/auv-LICENSE" >/dev/null 2>&1; then
  exit 0
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fetch() {
  curl --fail --silent --show-error --location --retry 3 "$1" -o "$tmp/$2"
  verify "$3" "$tmp/$2"
}

fetch "$release/auv-aarch64-apple-darwin.tar.gz" auv.tar.gz "$archive_sha"
fetch https://raw.githubusercontent.com/moeru-ai/auv/v0.0.44/LICENSE LICENSE "$license_sha"
tar -xzf "$tmp/auv.tar.gz" -C "$tmp" auv
verify "$binary_sha" "$tmp/auv"
mkdir -p "$dest"
install -m 644 "$tmp/LICENSE" "$dest/auv-LICENSE"
install -m 755 "$tmp/auv" "$dest/auv"
