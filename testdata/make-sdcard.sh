#!/bin/sh
# Builds a small fake NextUI card in testdata/sdcard, including files that an
# export must leave alone. Refuses to touch an existing one.
set -e
cd "$(dirname "$0")"
[ -e sdcard ] && { echo "testdata/sdcard already exists; remove it first" >&2; exit 1; }
mkdir -p "sdcard/Roms/Game Boy (GB)/.media" "sdcard/Roms/GBA (GBA)" sdcard/Saves/GB sdcard/Bios/GBA sdcard/.userdata/tg5040
echo "a save" > "sdcard/Saves/GB/Donkey Kong.gb.sav"
echo "homebrew" > "sdcard/Roms/Game Boy (GB)/My Homebrew.gb"
echo "a different Tetris" > "sdcard/Roms/Game Boy (GB)/Tetris.gb"
echo "settings" > sdcard/.userdata/tg5040/minuisettings.txt
echo "Created $(pwd)/sdcard"
