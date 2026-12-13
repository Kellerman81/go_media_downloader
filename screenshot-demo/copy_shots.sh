#!/bin/sh
# Copies the screenshots of shots.js into docs/screenshots (the README and the
# wiki link them from GitHub's main branch).
cd "$(dirname "$0")" || exit 1
mkdir -p ../docs/screenshots
for f in shots/*.png; do
	cp "$f" ../docs/screenshots/
done
ls shots/*.png | wc -l
