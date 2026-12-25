#!/usr/bin/env bash
# Builds the release archives and their checksums into dist/bin.
set -euo pipefail
cd "$(dirname "$0")/.."

version=$1
out=$PWD/dist/bin
rm -rf "$out"
mkdir -p "$out"
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  os=${target%/*} arch=${target#*/} name=proxmox-mcp-server
  work=$(mktemp -d)
  [ "$os" = windows ] && name+=.exe
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$work/$name" .
  cp LICENSE NOTICE README.md "$work/"
  archive=proxmox-mcp-server_${os}_${arch}
  if [ "$os" = windows ]; then
    (cd "$work" && zip -q "$out/$archive.zip" ./*)
  else
    tar -czf "$out/$archive.tar.gz" -C "$work" .
  fi
  rm -rf "$work"
done
(cd "$out" && sha256sum -- * > checksums.txt)
