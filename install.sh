#!/bin/sh
# Installs codeagent-router from a GitHub release into ~/.local/bin.
#   INSTALL_DIR  where to put the binary (default ~/.local/bin)
#   VERSION      a release such as 0.1.0 (default: the latest)
set -eu

REPO=sametbrr/codeagent-router
NAME=codeagent-router
DIR="${INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${VERSION:-latest}"

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) echo "$NAME: this script supports macOS and Linux. For Windows, download the .exe from https://github.com/$REPO/releases" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) echo "$NAME: unsupported processor $(uname -m)" >&2; exit 1 ;;
esac

file="$NAME-$os-$arch"
if [ "$VERSION" = latest ]; then
  base="https://github.com/$REPO/releases/latest/download"
else
  base="https://github.com/$REPO/releases/download/v${VERSION#v}"
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL -o "$tmp/$file" "$base/$file"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"

want=$(awk -v f="$file" '$2 == f { print $1 }' "$tmp/checksums.txt")
if command -v sha256sum >/dev/null 2>&1; then
  got=$(sha256sum "$tmp/$file" | awk '{ print $1 }')
else
  got=$(shasum -a 256 "$tmp/$file" | awk '{ print $1 }')
fi
if [ -z "$want" ] || [ "$want" != "$got" ]; then
  echo "$NAME: the download does not match its checksum; nothing was installed" >&2
  exit 1
fi

mkdir -p "$DIR"
chmod 755 "$tmp/$file"
mv "$tmp/$file" "$DIR/$NAME"

echo "Installed $("$DIR/$NAME" --version) in $DIR"
case ":$PATH:" in
  *":$DIR:"*) ;;
  *) echo "$DIR is not on your PATH. Add it to run $NAME by name." ;;
esac
