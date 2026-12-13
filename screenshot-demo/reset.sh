#!/bin/sh
# Puts the demo back after a test: stops the app, restores the committed
# config and database (git), and removes what tests leave in the media
# folders (files make_demo.py doesn't make). Media make_demo.py makes but a
# test changed: python3 make_demo.py (then the scans, see README.md).
cd "$(dirname "$0")" || exit 1

if [ -f app.pid ] && kill "$(cat app.pid)" 2>/dev/null; then
	sleep 3
fi

rm -f databases/data.db-wal databases/data.db-shm
rm -rf config/mail temp/* playlists/*

# The dev repo keeps the demo's config and database in git; a GitHub
# checkout ignores them and has the copies build_demo.sh saved.
if git ls-files --error-unmatch databases/data.db >/dev/null 2>&1; then
	git restore --source=HEAD --staged --worktree -- config/config.toml databases/data.db
	# State files the app writes into config/ (exports, suggestions, ...).
	git ls-files --others --exclude-standard -z -- config | xargs -0 -r rm -f
	git status --short -- . | grep -v '^??' || echo "config and database as committed"
elif [ -f databases/data.db.clean ] && [ -f config/config.toml.clean ]; then
	find config -maxdepth 1 -type f ! -name 'config.toml*' ! -name remember.key -delete
	cp config/config.toml.clean config/config.toml
	cp databases/data.db.clean databases/data.db
	echo "config and database as build_demo.sh made them"
else
	echo "no saved demo: run ./build_demo.sh" >&2
	exit 1
fi
