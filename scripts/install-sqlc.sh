#!/bin/sh
# Installs the pinned sqlc release binary into .bin/ (no CGO or C toolchain
# needed), verifying its SHA-256. Usage: sh scripts/install-sqlc.sh
# To upgrade: bump VERSION and replace the hashes with those of the new
# release's sqlc_<version>_<os>_<arch>.tar.gz assets.
set -eu

VERSION=1.31.1
BIN_DIR=${BIN_DIR:-.bin}

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $(uname -m) in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) echo "install-sqlc: unsupported architecture $(uname -m)" >&2; exit 1 ;;
esac

case "${os}_${arch}" in
  linux_amd64) sum=497ae4fcdfa64c5b0c311ffe4c2bd991e43991e82e5367792ed78bc2dca27354 ;;
  linux_arm64) sum=b7cae247740d0c51a1e657479e5b2d21e6fef428f596682a01bc55bf4ab8a23d ;;
  darwin_amd64) sum=c5af76772e3785d21663a62697056b383f07629979b1bd25b93872e73dbd519b ;;
  darwin_arm64) sum=21602158c99eb1f2bae197a66abfb1941d1e9e50b23125bb193349c6b1acc71e ;;
  *) echo "install-sqlc: no pinned build for ${os}_${arch}; use docker run sqlc/sqlc" >&2; exit 1 ;;
esac

if [ -x "$BIN_DIR/sqlc" ] && [ "$("$BIN_DIR/sqlc" version)" = "v$VERSION" ]; then
  exit 0
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL -o "$tmp/sqlc.tar.gz" \
  "https://github.com/sqlc-dev/sqlc/releases/download/v$VERSION/sqlc_${VERSION}_${os}_${arch}.tar.gz"

if command -v sha256sum >/dev/null; then
  got=$(sha256sum "$tmp/sqlc.tar.gz" | cut -d' ' -f1)
else
  got=$(shasum -a 256 "$tmp/sqlc.tar.gz" | cut -d' ' -f1)
fi
if [ "$got" != "$sum" ]; then
  echo "install-sqlc: checksum mismatch: got $got, want $sum" >&2
  exit 1
fi

mkdir -p "$BIN_DIR"
tar -xzf "$tmp/sqlc.tar.gz" -C "$tmp" sqlc
mv "$tmp/sqlc" "$BIN_DIR/sqlc"
chmod +x "$BIN_DIR/sqlc"
echo "installed sqlc v$VERSION to $BIN_DIR/sqlc"
