#!/bin/sh
# Builds the screenshot demo from the source: the app, its config
# (genconfig.go), the database (the app's migrations), the invented
# library (make_demo.py: media, covers, rows), and the app's photo and game
# scans. Every run makes the same library (fixed random seed; the dates
# follow today). Afterwards start it with run.sh: http://127.0.0.1:9393,
# admin / mysecure.
#
#   ./build_demo.sh            everything (a few minutes: ffmpeg makes the media)
#   ./build_demo.sh --db-only  config and database again, the media kept
#
# Needs: Go, Python 3 with Pillow, ffmpeg, curl, the Noto (or DejaVu) fonts
# and unprivileged user namespaces (unshare -r, see run.sh). It replaces the
# demo's config and database; reset.sh puts back the copy this script saves.
set -eu
cd "$(dirname "$0")"

only=""
[ "${1:-}" = "--db-only" ] && only="--db-only"

need() { command -v "$1" >/dev/null 2>&1 || { echo "build_demo.sh needs $1" >&2; exit 1; }; }
need go
need python3
need ffmpeg
need curl
need unshare
python3 -c 'import PIL' 2>/dev/null || { echo "build_demo.sh needs Python's Pillow (python3-pillow or pip install pillow)" >&2; exit 1; }

url=http://127.0.0.1:9393
jar=temp/build_demo.cookies

up() { curl -s -o /dev/null "$url/login"; }

start() {
	setsid ./run.sh >/dev/null 2>&1 &
	i=0
	until up; do
		i=$((i + 1))
		[ $i -gt 120 ] && { echo "the app didn't start: see app.out" >&2; exit 1; }
		sleep 1
	done
}

# stop waits for the process itself, not only the port: it still writes
# the database while it shuts down.
stop() {
	pid=$(cat app.pid 2>/dev/null || true)
	[ -n "$pid" ] && kill "$pid" 2>/dev/null || true
	i=0
	while up || { [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; }; do
		i=$((i + 1))
		[ $i -gt 60 ] && { echo "the app didn't stop" >&2; exit 1; }
		sleep 1
	done
	rm -f app.pid
}

# scan starts the photo or game scan as admin and waits until it is done.
scan() {
	token=$(awk '$6 == "csrf_token" { print $7 }' "$jar")
	curl -s -o /dev/null -b "$jar" -c "$jar" -X POST -H "X-CSRF-Token: $token" "$url/$1/scan"
	sleep 3
	while curl -s -b "$jar" "$url/$1/scan" | grep -q '"running":true'; do sleep 2; done
}

if up; then
	echo "== stopping the running demo"
	stop
fi

echo "== app"
(cd ../pkg/main && go build -o ../../screenshot-demo/app .)

echo "== config"
mkdir -p config databases temp
(cd ../pkg/main && go run ../../screenshot-demo/genconfig.go ../../screenshot-demo)

echo "== database (migrations)"
rm -f databases/data.db databases/data.db-wal databases/data.db-shm
start
stop

echo "== library (make_demo.py $only)"
python3 make_demo.py $only

echo "== photo and game scans"
start
rm -f "$jar"
curl -s -o /dev/null -c "$jar" -X POST --data-urlencode username=admin --data-urlencode password=mysecure "$url/login"
curl -s -o /dev/null -b "$jar" -c "$jar" "$url/photos"
scan photos
scan games
stop
rm -f "$jar"

echo "== game box art and details (make_demo.py --after-scan)"
python3 make_demo.py --after-scan

# The state reset.sh puts back where git doesn't keep the demo (a GitHub
# checkout ignores config.toml and data.db).
cp config/config.toml config/config.toml.clean
cp databases/data.db databases/data.db.clean

echo "done: start it with ./run.sh (http://127.0.0.1:9393, admin / mysecure)"
