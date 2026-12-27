#!/bin/sh
# Adds romance to your applications menu, for you only. Run it again to update.
# Without arguments, it installs the files next to it.
set -e
here=$(dirname "$0")
bin=${1:-$here/romance}
icon=${2:-$here/icon.svg}
entry=${3:-$here/romance.desktop}
target=$HOME/.local/bin/romance

install -D -m 755 "$bin" "$target"
install -D -m 644 "$icon" "$HOME/.local/share/icons/hicolor/scalable/apps/romance.svg"
mkdir -p "$HOME/.local/share/applications"
sed "s|@BIN@|$target|" "$entry" > "$HOME/.local/share/applications/romance.desktop"
echo "Installed $target. romance is in your applications menu."
