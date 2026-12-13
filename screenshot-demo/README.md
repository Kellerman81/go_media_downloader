# Screenshot demo

A complete, invented installation for the documentation screenshots
(`docs/screenshots`, used by the README and the wiki) and for trying pages
against a full library. Everything in it is made up here: titles, people,
covers, media files, photos and games. Nothing belongs to anyone, so the
pictures can be published.

Login: `admin` / `mysecure`, at <http://127.0.0.1:9393>.

## Building it

A checkout has only the scripts; one command makes the rest from the
source:

```sh
screenshot-demo/build_demo.sh      # a few minutes: ffmpeg makes the media
screenshot-demo/run.sh &           # http://127.0.0.1:9393, admin / mysecure
```

It needs Go, Python 3 with Pillow, ffmpeg, curl, the Noto fonts (or DejaVu)
and unprivileged user namespaces (`unshare -r`, see Paths below). It builds
the app, writes the config (`genconfig.go`), lets the app create the
database, makes the library (`make_demo.py`), runs the app's photo and game
scans and saves the result as `config/config.toml.clean` and
`databases/data.db.clean`, which `reset.sh` puts back. Every build makes
the same library (fixed random seed; the dates follow today).
`build_demo.sh --db-only` makes the config and database again and keeps the
media.

## Files

| What | Kept | Made by |
|---|---|---|
| `config/config.toml` | dev repo only | `genconfig.go` (config defaults plus the demo's groups, lists, indexers, clients, qualities, notifications and exports) |
| `databases/data.db` | dev repo only | the app (migrations) plus `make_demo.py` (library rows, accounts, requests, history, ratings, playlists, jobs) and the app's photo and game scans |
| `media/`, `cache/covers/` | on disk only | `make_demo.py` (ffmpeg videos and tones, EPUBs, CBZs, photos, ROMs, drawn covers) |
| `shots/` | on disk only | `shots.js`; `copy_shots.sh` copies them to `docs/screenshots` |
| `app` | on disk only | the build below |

Everything but the scripts and this README is in the shared `.gitignore`;
`sync_to_github.sh` copies only those to GitHub. The dev repo keeps
`config.toml` and `data.db` in git (added before the ignore rules), so its
`reset.sh` restores them from git; elsewhere it uses the `.clean` copies.

## Paths

`run.sh` starts the app in a private mount namespace (`unshare -rm`) with
this folder mounted at `/mnt/demo`. The config and the database use those
paths, so a screenshot shows `/mnt/demo/media/...` and nothing of this
machine. Run the app only through `run.sh`: started directly, it finds none
of its folders.

## Taking the screenshots again

```sh
# 1. Build the app from the current code
cd pkg/main && go build -o ../../screenshot-demo/app . && cd ../../screenshot-demo

# 2. Start it (port 9393); it runs in the background
setsid ./run.sh &

# 3. Screenshots: all, or only the names given (see the list in shots.js)
podman run --rm --network host -v "$PWD":/out:z ghcr.io/puppeteer/puppeteer \
  sh -c 'cp /out/shots.js ./s.js && node s.js'
./copy_shots.sh

# 4. Stop it
kill $(cat app.pid)
```

`shots/` must be writable for the container's user (`chmod 777 shots`). A new
page gets a line in the `shots` list of `shots.js`; the wiki links the images
by name (`https://raw.githubusercontent.com/.../main/docs/screenshots/<name>.png`).

## Testing changes

This is also the install for checking UI changes in a browser: it has every
media type, accounts, requests, history and a full config.

1. Build the current code into `app` and start it (steps 1 and 2 above).
2. Set up what the test needs: change the config, the database (Python's
   `sqlite3` on `databases/data.db`, local, not production), add files.
3. Drive it with puppeteer (as in `shots.js`); keep test scripts in the
   session scratchpad, not here.
4. `./reset.sh`: stops the app and restores the committed config and
   database. Media files a test added or changed in `media/` it removes by
   hand (or `python3 make_demo.py`, which makes all media again).

A deliberate change to the demo itself (new demo data, a new setting the
screenshots should show) is committed with its job instead.

The setup wizard's first run needs an install without configuration: start
a copy of `app` in a scratchpad folder with an empty `config/`, and the
`schema` and `static` links.

## Building the demo again

Only needed when the library should change or a migration makes the database
unusable: `./build_demo.sh` (above). In the dev repo, commit the new
`config/config.toml` and `databases/data.db` with the job that changed them.
The steps it runs: `genconfig.go` (from `pkg/main`), a first start of the
app (migrations), `make_demo.py` (media, covers and rows; `--db-only`: rows
only), the photo and game scans (POST `/photos/scan` and `/games/scan` as
admin), and `make_demo.py --after-scan` (box art and details of the games:
the scan takes box art only from eXo collections, and the metadata services
need keys).

`make_demo.py` runs with SQLite foreign keys on, so a row that points at a
missing one fails at once. The app's startup check would otherwise remove it
quietly: albums need `artists`, books and audiobooks `authors` rows.

## What it can't show

The suggestion row and the Suggestions page stay empty: their candidates
come from TMDB, and the demo has no API keys. The indexers, download clients
and notifications point at `example.org`, so the Config and Connection Check
pages list them as failing, which is what those pages are for.
