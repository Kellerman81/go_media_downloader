#!/bin/sh
# Starts the demo app on http://127.0.0.1:9393 (admin / mysecure).
#
# It runs in a private mount namespace with this folder mounted at
# /mnt/demo, the path the config and the database use, so the screenshots
# show /mnt/demo/media/... and nothing of this machine. Needs unprivileged
# user namespaces (unshare -r); stop it with: kill $(cat app.pid)
cd "$(dirname "$0")" || exit 1
[ -x app ] || { echo "no ./app: build it first (see README.md)"; exit 1; }
# pkg/main/schema and static on a dev machine; a GitHub checkout has them at
# the repo root only.
for d in schema static; do
	[ -e "$d" ] && continue
	if [ -d "../pkg/main/$d" ]; then ln -s "$(cd "../pkg/main/$d" && pwd)" "$d"; else ln -s "$(cd "../$d" && pwd)" "$d"; fi
done
mkdir -p logs temp playlists cache
exec unshare -rm sh -c '
	mount -t tmpfs none /mnt && mkdir /mnt/demo && mount --bind "$PWD" /mnt/demo || exit 1
	cd /mnt/demo && echo $$ > app.pid && exec ./app
' > app.out 2>&1
