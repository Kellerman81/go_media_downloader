#!/usr/bin/env python3
"""Builds the fictional library of the screenshot demo environment.

Run it with the app stopped, after the app created the database once
(migrations):

    python3 make_demo.py            # media, covers, database rows
    python3 make_demo.py --db-only  # only the database rows (media kept)
    python3 make_demo.py --after-scan  # after the app's photo and game scans:
                                       # box art and details of the games,
                                       # place names of the photos

Everything is invented: titles, people, covers (drawn here), media files
(generated with ffmpeg), photos and games. Nothing here belongs to anyone,
so the screenshots can go public. The random seed is fixed: every run makes
the same library.
"""

import datetime as dt
import io
import json
import math
import os
import random
import shutil
import sqlite3
import subprocess
import sys
import zipfile

from PIL import Image, ImageDraw, ImageFont

ROOT = os.path.dirname(os.path.abspath(__file__))
MEDIA = os.path.join(ROOT, "media")
COVERS = os.path.join(ROOT, "cache", "covers")
DB = os.path.join(ROOT, "databases", "data.db")
RND = random.Random(7)
TODAY = dt.date.today()
# The media folder as the app sees it: run.sh mounts this folder at /mnt/demo.
DATA = "/mnt/demo/media"


def host(path):
    return MEDIA + path[len(DATA):]


def size_of(path):
    """The size of a made media file, so the rows match the disk."""
    h = host(path)
    return os.path.getsize(h) if os.path.exists(h) else 0

# Fedora (google-noto) and Debian/Ubuntu (fonts-noto-core) keep the Noto
# fonts in different folders; DejaVu is the fallback of both.
FONT_DIRS = ["/usr/share/fonts/google-noto", "/usr/share/fonts/truetype/noto", "/usr/share/fonts/noto",
             "/usr/share/fonts/dejavu-sans-fonts", "/usr/share/fonts/dejavu-serif-fonts", "/usr/share/fonts/truetype/dejavu"]


def find_font(*names):
    for name in names:
        for d in FONT_DIRS:
            if os.path.exists(os.path.join(d, name)):
                return os.path.join(d, name)
    sys.exit("no font found of " + ", ".join(names) + ": install the Noto fonts (fonts-noto-core or google-noto-sans-fonts)")


SANS = find_font("NotoSans-Bold.ttf", "DejaVuSans-Bold.ttf")
SERIF = find_font("NotoSerif-Bold.ttf", "DejaVuSerif-Bold.ttf")
SANS_R = find_font("NotoSans-Regular.ttf", "DejaVuSans.ttf")

PALETTES = [
    ("#0f2027", "#2c5364", "#f0c27b"), ("#3a1c71", "#d76d77", "#ffaf7b"), ("#134e5e", "#71b280", "#f7f7d4"),
    ("#232526", "#414345", "#e94057"), ("#1d2b64", "#f8cdda", "#ffffff"), ("#42275a", "#734b6d", "#ffd194"),
    ("#0b486b", "#f56217", "#fff3b0"), ("#355c7d", "#6c5b7b", "#f8b195"), ("#1f4037", "#99f2c8", "#ffffff"),
    ("#2b5876", "#4e4376", "#f9d423"), ("#c33764", "#1d2671", "#ffe29f"), ("#16222a", "#3a6073", "#a8ff78"),
]


# ---------- drawing ----------

def font(path, size):
    return ImageFont.truetype(path, size)


def gradient(w, h, top, bottom):
    img = Image.new("RGB", (w, h), top)
    t, b = Image.new("RGB", (1, 1), top).getpixel((0, 0)), Image.new("RGB", (1, 1), bottom).getpixel((0, 0))
    d = ImageDraw.Draw(img)
    for y in range(h):
        f = y / max(h - 1, 1)
        d.line([(0, y), (w, y)], fill=tuple(int(t[i] + (b[i] - t[i]) * f) for i in range(3)))
    return img


def wrap(d, text, fnt, width):
    lines, cur = [], ""
    for word in text.split():
        test = (cur + " " + word).strip()
        if d.textlength(test, font=fnt) <= width:
            cur = test
        else:
            if cur:
                lines.append(cur)
            cur = word
    if cur:
        lines.append(cur)
    return lines


def cover(title, sub, w, h, seed, style="poster"):
    """A cover: gradient, an abstract motif, the title and a small line."""
    r = random.Random(seed)
    top, bottom, accent = PALETTES[seed % len(PALETTES)]
    img = gradient(w, h, top, bottom)
    d = ImageDraw.Draw(img, "RGBA")
    motif = seed % 4
    if motif == 0:  # rings
        cx, cy = w * r.uniform(.3, .7), h * r.uniform(.25, .45)
        for i in range(12, 0, -1):
            rad = i * w / 14
            d.ellipse([cx - rad, cy - rad, cx + rad, cy + rad], outline=(255, 255, 255, 18 + i * 3), width=3)
    elif motif == 1:  # moon and hills
        rad = w * .12
        cx, cy = w * r.uniform(.6, .8), h * .22
        d.ellipse([cx - rad, cy - rad, cx + rad, cy + rad], fill=(255, 255, 240, 220))
        for k, alpha in ((0, 90), (1, 140), (2, 200)):
            pts = [(0, h)]
            for x in range(0, w + 40, 40):
                pts.append((x, h * (.55 + .1 * k) + math.sin(x / 70 + k * 2 + seed) * h * .04))
            pts.append((w, h))
            d.polygon(pts, fill=(0, 0, 0, alpha))
    elif motif == 2:  # bubbles
        for _ in range(14):
            rad = r.uniform(.04, .16) * w
            cx, cy = r.uniform(0, w), r.uniform(0, h * .7)
            d.ellipse([cx - rad, cy - rad, cx + rad, cy + rad], fill=(255, 255, 255, r.randint(15, 60)))
    else:  # stripes
        for i in range(-h, w, 36):
            d.line([(i, 0), (i + h, h)], fill=(255, 255, 255, 22), width=12)
    tf = font(SERIF if seed % 2 else SANS, int(w * (.085 if style != "square" else .075)))
    lines = wrap(d, title.upper() if seed % 3 == 0 else title, tf, w * .84)
    lh = int(tf.size * 1.15)
    y = int(h * (.62 if style != "square" else .55)) - lh * len(lines) // 2
    for line in lines:
        tw = d.textlength(line, font=tf)
        d.text(((w - tw) / 2 + 2, y + 2), line, font=tf, fill=(0, 0, 0, 120))
        d.text(((w - tw) / 2, y), line, font=tf, fill=accent)
        y += lh
    if sub:
        sf = font(SANS_R, int(w * .04))
        tw = d.textlength(sub, font=sf)
        d.text(((w - tw) / 2, h * .9), sub, font=sf, fill=(255, 255, 255, 210))
    return img


def save(img, path, quality=88):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    img.save(path, quality=quality)


def landscape(seed, w=1600, h=1067):
    """A photo-like landscape: sky, sun, mountains, water or a field."""
    r = random.Random(seed)
    skies = [("#87ceeb", "#ffe4b5"), ("#2c3e50", "#fd746c"), ("#4ca1af", "#c4e0e5"), ("#ff7e5f", "#feb47b"), ("#614385", "#516395")]
    top, bottom = skies[seed % len(skies)]
    img = gradient(w, h, top, bottom)
    d = ImageDraw.Draw(img, "RGBA")
    sx, sy, sr = r.uniform(.2, .8) * w, r.uniform(.15, .35) * h, r.uniform(40, 90)
    d.ellipse([sx - sr, sy - sr, sx + sr, sy + sr], fill=(255, 245, 200, 230))
    for k in range(3):
        base = h * (.5 + .1 * k)
        pts = [(0, h)]
        x = 0
        while x <= w:
            pts.append((x, base - r.uniform(0, h * (.25 - .06 * k))))
            x += r.randint(80, 220)
        pts += [(w, base), (w, h)]
        shade = 40 + 40 * k
        d.polygon(pts, fill=(shade // 2, shade, shade // 2 + 20, 255))
    if seed % 2:
        d.rectangle([0, h * .78, w, h], fill=(40, 90, 140, 200))
        for _ in range(40):
            x, y = r.uniform(0, w), r.uniform(h * .79, h)
            d.line([(x, y), (x + r.uniform(20, 80), y)], fill=(255, 255, 255, 60), width=2)
    return img


# ---------- media files ----------

def ffmpeg(*args):
    subprocess.run(["ffmpeg", "-hide_banner", "-loglevel", "error", "-y", *args], check=True)


def video_from_image(img_path, out, seconds=6):
    os.makedirs(os.path.dirname(out), exist_ok=True)
    ffmpeg("-loop", "1", "-i", img_path, "-f", "lavfi", "-i", f"sine=frequency=330:duration={seconds}",
           "-t", str(seconds), "-vf", "scale=1280:720:force_original_aspect_ratio=decrease,pad=1280:720:(ow-iw)/2:(oh-ih)/2,format=yuv420p",
           "-r", "24", "-c:v", "libx264", "-preset", "veryfast", "-c:a", "aac", "-shortest", "-movflags", "+faststart", out)


def tone(out, freq, seconds=8):
    os.makedirs(os.path.dirname(out), exist_ok=True)
    ffmpeg("-f", "lavfi", "-i", f"sine=frequency={freq}:duration={seconds}", "-c:a", "libmp3lame", "-b:a", "128k", out)


def epub(out, title, author, chapters, cover_img):
    os.makedirs(os.path.dirname(out), exist_ok=True)
    buf = io.BytesIO()
    cover_img.convert("RGB").save(buf, "JPEG", quality=85)
    with zipfile.ZipFile(out, "w") as z:
        z.writestr(zipfile.ZipInfo("mimetype"), "application/epub+zip", compress_type=zipfile.ZIP_STORED)
        z.writestr("META-INF/container.xml", '<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">'
                   '<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>')
        items, spine = ['<item id="cover" href="cover.jpg" media-type="image/jpeg" properties="cover-image"/>',
                        '<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>'], []
        nav = []
        for i, (head, text) in enumerate(chapters, 1):
            z.writestr(f"OEBPS/ch{i}.xhtml", f'<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>{head}</title></head>'
                       f'<body><h1>{head}</h1>' + "".join(f"<p>{p}</p>" for p in text) + "</body></html>")
            items.append(f'<item id="ch{i}" href="ch{i}.xhtml" media-type="application/xhtml+xml"/>')
            spine.append(f'<itemref idref="ch{i}"/>')
            nav.append(f'<li><a href="ch{i}.xhtml">{head}</a></li>')
        z.writestr("OEBPS/nav.xhtml", '<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">'
                   f'<head><title>{title}</title></head><body><nav epub:type="toc"><ol>{"".join(nav)}</ol></nav></body></html>')
        z.writestr("OEBPS/cover.jpg", buf.getvalue())
        z.writestr("OEBPS/content.opf", '<?xml version="1.0" encoding="utf-8"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">'
                   f'<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="id">demo-{abs(hash(title))}</dc:identifier><dc:title>{title}</dc:title>'
                   f'<dc:creator>{author}</dc:creator><dc:language>en</dc:language><meta property="dcterms:modified">2026-01-01T00:00:00Z</meta></metadata>'
                   f'<manifest>{"".join(items)}</manifest><spine>{"".join(spine)}</spine></package>')


def comic_pages(title, number, seed, n=8):
    pages = []
    for p in range(n):
        if p == 0:
            pages.append(cover(f"{title} #{number}", "Demo Comics", 800, 1200, seed + 100))
            continue
        r = random.Random(seed * 31 + p)
        img = Image.new("RGB", (800, 1200), "white")
        d = ImageDraw.Draw(img)
        rows = r.choice([2, 3])
        y = 30
        for _ in range(rows):
            hgt = (1140 - 20 * (rows - 1)) // rows
            cols = r.choice([1, 2])
            x = 30
            for _ in range(cols):
                wid = (740 - 20 * (cols - 1)) // cols
                panel = landscape(r.randint(0, 999), wid, hgt)
                img.paste(panel, (x, y))
                d.rectangle([x, y, x + wid, y + hgt], outline="black", width=5)
                bx, by = x + 20, y + 20
                d.rounded_rectangle([bx, by, bx + 220, by + 70], 20, fill="white", outline="black", width=3)
                d.text((bx + 16, by + 20), r.choice(["Look out!", "Over here.", "Not again...", "We made it!", "Hmm."]),
                       font=font(SANS, 22), fill="black")
                x += wid + 20
            y += hgt + 20
        pages.append(img)
    return pages


def cbz(out, pages):
    os.makedirs(os.path.dirname(out), exist_ok=True)
    with zipfile.ZipFile(out, "w") as z:
        for i, p in enumerate(pages, 1):
            b = io.BytesIO()
            p.save(b, "JPEG", quality=80)
            z.writestr(f"{i:03d}.jpg", b.getvalue())


# ---------- the library ----------

def slug(s):
    return "".join(ch if ch.isalnum() else "-" for ch in s.lower()).strip("-").replace("--", "-")


GENRES = ["Drama", "Comedy", "Romance", "Thriller", "Science Fiction", "Adventure", "Mystery", "Family", "Animation", "Documentary"]
PEOPLE = ["Mara Lindqvist", "Theo Okafor", "Ines Varga", "Jonah Pell", "Ruth Calloway", "Samir Haddad", "Lena Ortmann", "Owen Brightwater",
          "Clara Ivers", "Felix Marrow", "Nadia Sorel", "Victor Ames", "June Halberg", "Pavel Moreau", "Elena Strand", "Hugo Tamsin"]
STUDIOS = ["Northlight Pictures", "Harbor & Pine", "Blue Lantern Films", "Copperleaf Studio"]

MOVIES = [
    ("A Quiet Kind of Thunder", 2016, "Drama,Romance", "A lighthouse keeper's daughter returns home and finds the town changed."),
    ("Echoes of Andromeda", 2025, "Science Fiction,Adventure", "A deep-space radio operator hears a signal that repeats her own voice."),
    ("Foxes in the Snow", 2017, "Family,Animation", "Two young foxes search for their way home through the first winter storm."),
    ("Glass Harbor", 2020, "Thriller,Mystery", "A harbor master uncovers a smuggling ring hidden behind a glassworks."),
    ("Midnight at the Copper Diner", 2018, "Comedy,Romance", "One night, one diner, six strangers and a broken jukebox."),
    ("Neon Tides", 2024, "Science Fiction,Thriller", "In a flooded city, a courier carries a message nobody wants delivered."),
    ("The Orchard Letters", 2019, "Romance,Drama", "Letters hidden in an old apple orchard connect two lovers fifty years apart."),
    ("Paper Lanterns", 2021, "Family,Comedy", "A grandfather and his grandson build a thousand lanterns for the summer festival."),
    ("Saltwater Kings", 2015, "Adventure,Drama", "Three brothers inherit a fishing boat and a debt they did not know about."),
    ("The Last Cartographer", 2022, "Adventure,Mystery", "A mapmaker is hired to chart an island that appears on no map."),
    ("Winter's Second Act", 2023, "Comedy,Drama", "A retired actress agrees to direct the village Christmas play."),
    ("Signal and Noise", 2020, "Thriller,Science Fiction", "A data analyst finds a pattern that predicts the stock market - and her own life."),
    ("Harvest Moon Café", 2026, "Romance,Comedy", "A chef opens a café in a small town just before the harvest festival."),
    ("Under a Paper Sky", 2026, "Animation,Family", "A girl folds a paper airplane that carries her across the world."),
    ("The Clockmaker's Apprentice", 2018, "Family,Adventure", "An apprentice discovers that the town clock keeps more than time."),
    ("Riverbend Reunion", 2021, "Drama,Comedy", "Ten years after graduation, a class meets again at the old river camp."),
]

SERIES = [
    ("Northern Lights Station", 2021, "Drama,Mystery", "A research station in the Arctic where nothing is as quiet as it seems.", "Polar One"),
    ("The Bakery on Elm Street", 2019, "Comedy,Family", "A family runs a bakery, and the whole street drops by.", "Harbor TV"),
    ("Starfall Academy", 2022, "Science Fiction,Adventure", "Cadets train to pilot ships at an academy built on a fallen star.", "Nova+"),
    ("Coastline Detectives", 2018, "Thriller,Mystery", "Two detectives solve crimes along a rugged coast.", "Polar One"),
    ("Garden Diaries", 2023, "Documentary", "A year in the life of community gardens around the world.", "Greenline"),
    ("Hearts in Harmony", 2024, "Romance,Drama", "A music teacher and a widowed father share more than a choir.", "Harbor TV"),
]

ARTISTS = [("The Velvet Pines", "Indie"), ("Mira Solace", "Pop"), ("Copper & Coal", "Folk"), ("Neon Harbor", "Electronic"),
           ("The Lantern Choir", "Classical"), ("Juniper Road", "Country")]
ALBUMS = [(0, "Evergreen Static", 2019), (0, "Paper Boats", 2023), (1, "Glasshouse", 2021), (2, "Hollow Hills", 2018),
          (3, "Midnight Arcade", 2022), (4, "Winter Hymns", 2020), (5, "Dusty Miles", 2024), (1, "Afterglow", 2025)]
TRACK_WORDS = ["Morning", "River", "Gold", "Echo", "Lantern", "Satellite", "Harbor", "Ember", "Silver", "Northbound", "Wildflower", "Static"]

AUTHORS = ["Evelyn Hart", "Marcus Blythe", "Sofia Lindgren", "Arthur Penrose", "Hanna Weiß", "Ruben Calder"]
AUDIOBOOKS = [("The Salt Road", 0, 2022, 9.5), ("Letters from the Lighthouse", 1, 2020, 7.2), ("A Year of Small Things", 2, 2023, 5.4),
              ("The Clockwork Garden", 3, 2019, 11.1), ("Northern Rain", 4, 2024, 8.0), ("The Mapmaker's Daughter", 5, 2021, 10.3)]
BOOKS = [("The Glass Orchard", 0, 2018, "Fiction"), ("Quiet Machines", 1, 2021, "Science Fiction"), ("Saltwater Recipes", 2, 2022, "Cooking"),
         ("The Long Winter Walk", 3, 2017, "Travel"), ("Hidden Rivers", 4, 2023, "Nature"), ("Paper Moons", 5, 2020, "Fiction"),
         ("A Short History of Lanterns", 0, 2024, "History"), ("The Patient Gardener", 2, 2025, "Gardening")]
COMICS = [("Skyward Couriers", 1, 2024, "Northwind Comics"), ("Skyward Couriers", 2, 2024, "Northwind Comics"),
          ("Skyward Couriers", 3, 2025, "Northwind Comics"), ("The Iron Lantern", 1, 2023, "Copperleaf Press"),
          ("The Iron Lantern", 2, 2023, "Copperleaf Press"), ("Moonlit Kitchen", 1, 2025, "Harbor Ink")]
GAMES = [("nes", "Star Rally (Demo)", ".nes"), ("nes", "Castle of Echoes (Demo)", ".nes"), ("snes", "Crystal Harbor (Demo)", ".sfc"),
         ("snes", "Sky Couriers (Demo)", ".sfc"), ("gba", "Lantern Quest (Demo)", ".gba"), ("gba", "Pocket Orchard (Demo)", ".gba"),
         ("genesis", "Neon Racer (Demo)", ".gen"), ("genesis", "Tide Runner (Demo)", ".gen"), ("gb", "Foxes in the Snow (Demo)", ".gb"),
         ("gb", "Puzzle Lighthouse (Demo)", ".gb")]
PLATFORMS = {"nes": "Nintendo Entertainment System", "snes": "Super Nintendo Entertainment System", "gba": "Nintendo Game Boy Advance",
             "genesis": "Sega Genesis", "gb": "Nintendo Game Boy"}


def make_media():
    """The files: videos, music, books, comics, photos, games, and covers."""
    for d in ("movies", "series", "music", "audiobooks", "books", "comics", "photos", "games", "downloads"):
        shutil.rmtree(os.path.join(MEDIA, d), ignore_errors=True)
        os.makedirs(os.path.join(MEDIA, d), exist_ok=True)
    shutil.rmtree(COVERS, ignore_errors=True)
    os.makedirs(COVERS, exist_ok=True)

    tmp = os.path.join(ROOT, "temp")
    os.makedirs(tmp, exist_ok=True)

    for i, (title, year, *_rest) in enumerate(MOVIES, 1):
        img = cover(title, str(year), 600, 900, i)
        save(img, os.path.join(COVERS, f"movie-{i}.jpg"))
        if i <= 12:
            still = os.path.join(tmp, f"still-{i}.jpg")
            save(cover(title, "", 1280, 720, i + 50, "still"), still)
            video_from_image(still, os.path.join(MEDIA, "movies", f"{title} ({year})", f"{title} ({year}) 1080p WEB-DL.mp4"))

    for i, (title, year, *_rest) in enumerate(SERIES, 1):
        save(cover(title, str(year), 600, 900, i + 20), os.path.join(COVERS, f"series-{i}.jpg"))
        still = os.path.join(tmp, f"series-{i}.jpg")
        save(cover(title, "", 1280, 720, i + 70, "still"), still)
        first = None
        for s in (1, 2):
            for e in range(1, 5):
                if i % 3 == 0 and s == 2:
                    continue
                out = os.path.join(MEDIA, "series", title, f"Season {s}", f"{title} - S{s:02d}E{e:02d} 1080p.mp4")
                if first is None:
                    video_from_image(still, out)
                    first = out
                else:
                    os.makedirs(os.path.dirname(out), exist_ok=True)
                    shutil.copy(first, out)

    for i, (artist, title, year) in enumerate(ALBUMS, 1):
        name = ARTISTS[artist][0]
        folder = os.path.join(MEDIA, "music", name, f"{title} ({year})")
        img = cover(title, name, 800, 800, i + 30, "square")
        save(img, os.path.join(folder, "cover.jpg"))
        save(img, os.path.join(COVERS, f"album-{i}.jpg"))
        for t in range(1, 7):
            tone(os.path.join(folder, f"{t:02d} - {track_title(i, t)}.mp3"), 220 + 40 * t + 10 * i)

    for i, (title, author, year, _hours) in enumerate(AUDIOBOOKS, 1):
        folder = os.path.join(MEDIA, "audiobooks", AUTHORS[author], title)
        img = cover(title, AUTHORS[author], 800, 800, i + 40, "square")
        save(img, os.path.join(folder, "cover.jpg"))
        save(img, os.path.join(COVERS, f"audiobook-{i}.jpg"))
        for p in (1, 2):
            tone(os.path.join(folder, f"{title} - Part {p}.mp3"), 180 + 30 * p, 10)

    for i, (title, author, year, _genre) in enumerate(BOOKS, 1):
        img = cover(title, AUTHORS[author], 600, 900, i + 60)
        save(img, os.path.join(COVERS, f"book-{i}.jpg"))
        folder = os.path.join(MEDIA, "books", AUTHORS[author])
        save(img, os.path.join(folder, title, "cover.jpg"))
        chapters = [(f"Chapter {c}", [lorem(RND, 6) for _ in range(8)]) for c in range(1, 5)]
        epub(os.path.join(folder, title, f"{title}.epub"), title, AUTHORS[author], chapters, img)

    for i, (series, number, year, _pub) in enumerate(COMICS, 1):
        pages = comic_pages(series, number, i)
        save(pages[0], os.path.join(COVERS, f"comic-{i}.jpg"))
        cbz(os.path.join(MEDIA, "comics", series, f"{series} {number:03d} ({year}).cbz"), pages)

    events = [("2025", "Summer at the Lake"), ("2025", "Mountain Hike"), ("2026", "Spring Garden"), ("2026", "Coast Trip")]
    n = 0
    for year, event in events:
        for k in range(6):
            n += 1
            img = landscape(n)
            exif = Image.Exif()
            month = {"Summer at the Lake": 7, "Mountain Hike": 9, "Spring Garden": 4, "Coast Trip": 8}[event]
            exif[0x0132] = f"{year}:{month:02d}:{10 + k:02d} {9 + k:02d}:30:00"
            exif[0x8769] = {0x9003: f"{year}:{month:02d}:{10 + k:02d} {9 + k:02d}:30:00"}
            exif[0x8825] = gps_ifd(*photo_position(event, k))
            path = os.path.join(MEDIA, "photos", year, event, f"IMG_{1000 + n}.jpg")
            os.makedirs(os.path.dirname(path), exist_ok=True)
            img.save(path, quality=85, exif=exif)

    for k, (system, title, ext) in enumerate(GAMES):
        rom = os.path.join(MEDIA, "games", "roms", system, title + ext)
        os.makedirs(os.path.dirname(rom), exist_ok=True)
        data = bytearray(RND.randbytes(32768))
        if ext == ".nes":
            data[:4] = b"NES\x1a"
        with open(rom, "wb") as f:
            f.write(data)
        box = cover(title.replace(" (Demo)", ""), PLATFORMS[system], 600, 840, k + 80)
        save(box, os.path.join(MEDIA, "games", "Images", PLATFORMS[system], "Box - Front", title + ".png"))

    shutil.rmtree(tmp, ignore_errors=True)


LOREM = ("the harbor wind carried old songs across the water while lanterns flickered in the windows of the quiet town and "
         "somewhere beyond the hills a train whistled its way toward morning").split()


def lorem(r, sentences):
    out = []
    for _ in range(sentences):
        words = [r.choice(LOREM) for _ in range(r.randint(8, 16))]
        out.append(" ".join(words).capitalize() + ".")
    return " ".join(out)


def track_title(album, track):
    r = random.Random(album * 10 + track)
    return f"{r.choice(TRACK_WORDS)} {r.choice(TRACK_WORDS)}"


# ---------- database ----------

def make_db():
    c = sqlite3.connect(DB)
    c.execute("PRAGMA foreign_keys = ON")
    q = lambda sql, *a: c.execute(sql, a)
    qid = lambda name: c.execute("select id from qualities where name = ?", (name,)).fetchone()[0]
    res1080, res2160, webdl, bluray, h264, h265, aac, ac3 = (qid(n) for n in ("1080p", "2160p", "webdl", "bluray", "h264", "h265", "aac", "ac3"))

    for t in ("movies", "dbmovies", "movie_files", "movie_histories", "series", "dbseries", "dbserie_episodes", "serie_episodes",
              "serie_episode_files", "serie_episode_histories", "dbartists", "dbalbums", "dbalbum_artists", "dbtracks", "albums", "album_files",
              "album_histories", "dbauthors", "dbaudiobooks", "dbaudiobook_authors", "audiobooks", "audiobook_files", "dbbooks", "books",
              "book_files", "dbcomics", "comics", "comic_files", "media_cast", "media_companies", "media_related", "media_requests",
              "play_history", "ratings", "artists", "authors", "playlists", "playlist_items", "job_histories", "user_notifications", "contact_messages",
              "media_reports", "metadata_translations"):
        q(f"delete from {t}")
    q("delete from users where username != 'admin'")

    now = dt.datetime.now()

    def ago(days, hours=0):
        return (now - dt.timedelta(days=days, hours=hours)).strftime("%Y-%m-%d %H:%M:%S")

    # Movies: 12 downloaded, 2 missing, 2 still to come (calendar).
    for i, (title, year, genres, overview) in enumerate(MOVIES, 1):
        release = dt.date(year, 1 + i % 12, 1 + i % 27)
        if i in (13, 14):
            release = TODAY + dt.timedelta(days=6 + i)
        q("insert into dbmovies (id, title, year, genres, overview, vote_average, vote_count, runtime, release_date, imdb_id, moviedb_id, "
          "poster, original_language, tagline, status, slug, certification, age_min, popularity, created_at) values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
          i, title, year, genres, overview, round(5.8 + (i * 37 % 30) / 10, 1), 300 + i * 117, 88 + i * 3, release.isoformat(),
          f"tt99{i:05d}", 990000 + i, f"/demo-{i}.jpg", "en", "", "Released" if i < 13 else "Post Production", slug(title),
          "PG-13" if i % 3 else "PG", 12 if i % 3 else 6, 10.5 + i, ago(60 - i * 3))
        listname = "Favorites" if i % 3 else "Watchlist"
        missing = 0 if i <= 12 else 1
        q("insert into movies (id, dbmovie_id, listname, quality_profile, missing, quality_reached, rootpath, created_at) values (?,?,?,?,?,?,?,?)",
          i, i, listname, "HD", missing, 1 if i % 4 == 0 else 0, os.path.join(DATA, "movies", f"{title} ({year})"), ago(60 - i * 3))
        if i <= 12:
            loc = os.path.join(DATA, "movies", f"{title} ({year})", f"{title} ({year}) 1080p WEB-DL.mp4")
            q("insert into movie_files (id, movie_id, dbmovie_id, location, filename, extension, quality_profile, resolution_id, quality_id, codec_id, "
              "audio_id, height, width, file_size, runtime_seconds, languages, created_at) values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
              i, i, i, loc, os.path.basename(loc), "mp4", "HD", res1080, webdl, h264, aac, 1080, 1920, 4_200_000_000 + i * 10_000_000,
              6000 + i * 60, "en", ago(40 - i * 2))
            q("insert into movie_histories (title, url, indexer, type, target, downloaded_at, quality_profile, resolution_id, quality_id, codec_id, audio_id, "
              "movie_id, dbmovie_id, download_client, download_state, created_at) values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
              f"{title.replace(' ', '.')}.{year}.1080p.WEB-DL.H264-DEMO", "https://indexer.example.org/getnzb/demo", "NZBgeek", "movie",
              os.path.dirname(loc), ago(40 - i * 2), "HD", res1080, webdl, h264, aac, i, i, "SABnzbd", "imported", ago(40 - i * 2))
        for p in range(4):
            person = (i * 3 + p) % len(PEOPLE)
            q("insert into media_cast (kind, db_id, position, person_id, name, character) values ('movie',?,?,?,?,?)",
              i, p, 5000 + person, PEOPLE[person], ["Captain", "The Baker", "Narrator", "Detective"][p])
        q("insert into media_companies (kind, db_id, role, position, company_id, name) values ('movie',?,'production',0,?,?)",
          i, 700 + i % 4, STUDIOS[i % 4])

    # Series: two seasons of four episodes (one season for every third),
    # the newest episodes still to come.
    ep_id = 0
    for i, (title, year, genre, overview, network) in enumerate(SERIES, 1):
        q("insert into dbseries (id, seriename, firstaired, genre, overview, rating, siterating, siterating_count, network, status, thetvdb_id, imdb_id, slug, poster, "
          "identifiedby, language, runtime, certification, age_min, created_at) values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
          i, title, f"{year}-03-01", genre, overview, f"{7.1 + i * .2:.1f}", f"{8.4 - i * .5:.1f}", str(40 + i * 23), network, "Continuing", 880000 + i, f"tt88{i:05d}",
          slug(title), f"/demo-s{i}.jpg", "ep", "en", "45", "TV-PG", 12, ago(80 - i * 5))
        q("insert into series (id, dbserie_id, listname, quality_profile, rootpath, created_at) values (?,?,?,?,?,?)",
          i, i, "Shows", "HD", os.path.join(DATA, "series", title), ago(80 - i * 5))
        for s in (1, 2):
            for e in range(1, 5):
                ep_id += 1
                aired = dt.date(year + s - 1, 3, 1) + dt.timedelta(weeks=e)
                exists = not (i % 3 == 0 and s == 2)
                if s == 2 and e == 4 and i in (1, 2):
                    aired = TODAY + dt.timedelta(days=2 + i * 3)
                    exists = False
                q("insert into dbserie_episodes (id, dbserie_id, season, episode, identifier, title, first_aired, overview, runtime) values (?,?,?,?,?,?,?,?,?)",
                  ep_id, i, str(s), str(e), f"S{s:02d}E{e:02d}", f"{['Arrival', 'The Storm', 'Old Friends', 'Turning Point'][e - 1]}",
                  aired.isoformat(), lorem(random.Random(ep_id), 2), 44)
                q("insert into serie_episodes (id, serie_id, dbserie_id, dbserie_episode_id, missing, quality_profile) values (?,?,?,?,?,?)",
                  ep_id, i, i, ep_id, 0 if exists else 1, "HD")
                if exists:
                    loc = os.path.join(DATA, "series", title, f"Season {s}", f"{title} - S{s:02d}E{e:02d} 1080p.mp4")
                    q("insert into serie_episode_files (serie_id, serie_episode_id, dbserie_episode_id, dbserie_id, location, filename, extension, "
                      "quality_profile, resolution_id, quality_id, codec_id, audio_id, height, width, file_size, runtime_seconds, created_at) "
                      "values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
                      i, ep_id, ep_id, i, loc, os.path.basename(loc), "mp4", "HD", res1080, webdl, h265, ac3, 1080, 1920,
                      1_400_000_000, 2640, ago(30 - e - s * 4 + i))
                    q("insert into serie_episode_histories (title, url, indexer, type, target, downloaded_at, quality_profile, serie_id, "
                      "serie_episode_id, dbserie_episode_id, dbserie_id, download_client, download_state, created_at) values (?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
                      f"{title.replace(' ', '.')}.S{s:02d}E{e:02d}.1080p.WEB.H265-DEMO", "https://indexer.example.org/getnzb/demo", "NZBgeek", "series",
                      os.path.dirname(loc), ago(30 - e - s * 4 + i), "HD", i, ep_id, ep_id, i, "SABnzbd", "imported", ago(30 - e - s * 4 + i))
        for p in range(3):
            person = (i * 5 + p) % len(PEOPLE)
            q("insert into media_cast (kind, db_id, position, person_id, name, character) values ('series',?,?,?,?,?)",
              i, p, 5000 + person, PEOPLE[person], ["Lead", "Neighbor", "The Doctor"][p])

    # Music.
    for i, (name, genre) in enumerate(ARTISTS, 1):
        q("insert into dbartists (id, name, sort_name, genres, slug, country) values (?,?,?,?,?,?)", i, name, name, genre, slug(name), "US")
        q("insert into artists (id, listname, dbartist_id) values (?,?,?)", i, "Albums", i)
    track_id = 0
    for i, (artist, title, year) in enumerate(ALBUMS, 1):
        folder = os.path.join(DATA, "music", ARTISTS[artist][0], f"{title} ({year})")
        q("insert into dbalbums (id, title, year, release_date, release_type, format, label, total_tracks, genres, slug, cover_url) values (?,?,?,?,?,?,?,?,?,?,?)",
          i, title, year, f"{year}-05-01", "Album", "Digital Media", "Demo Records", 6, ARTISTS[artist][1], slug(title), "")
        q("insert into dbalbum_artists (dbalbum_id, dbartist_id, position) values (?,?,0)", i, artist + 1)
        q("insert into albums (id, dbalbum_id, listname, quality_profile, rootpath, artist_id, created_at) values (?,?,?,?,?,?,?)",
          i, i, "Albums", "Music", folder, artist + 1, ago(50 - i * 4))
        for t in range(1, 7):
            track_id += 1
            name = track_title(i, t)
            q("insert into dbtracks (id, dbalbum_id, title, disc_number, track_number, runtime_ms) values (?,?,?,?,?,?)", track_id, i, name, 1, t, 8000)
            loc = os.path.join(folder, f"{t:02d} - {name}.mp3")
            q("insert into album_files (id, album_id, dbalbum_id, dbtrack_id, location, filename, extension, format, quality_profile, file_size, bitrate, "
              "runtime_ms, disc_number, track_number) values (?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
              track_id, i, i, track_id, loc, os.path.basename(loc), "mp3", "MP3", "Music", size_of(loc), 128, 8000, 1, t)
        q("insert into album_histories (title, url, indexer, type, target, downloaded_at, quality_profile, album_id, dbalbum_id, download_client, download_state, created_at) "
          "values (?,?,?,?,?,?,?,?,?,?,?,?)", f"{ARTISTS[artist][0]} - {title} ({year}) [FLAC]", "https://indexer.example.org/getnzb/demo",
          "NZBgeek", "album", folder, ago(50 - i * 4), "Music", i, i, "SABnzbd", "imported", ago(50 - i * 4))

    # Authors, audiobooks, books.
    for i, name in enumerate(AUTHORS, 1):
        q("insert into dbauthors (id, name, bio, slug) values (?,?,?,?)", i, name, lorem(random.Random(i), 2), slug(name))
        q("insert into authors (id, listname, dbauthor_id) values (?,?,?)", i, "Reading", i)
    for i, (title, author, year, hours) in enumerate(AUDIOBOOKS, 1):
        folder = os.path.join(DATA, "audiobooks", AUTHORS[author], title)
        q("insert into dbaudiobooks (id, title, description, publisher, release_date, runtime_minutes, language, average_rating, ratings_count, year, slug, "
          "cover_url, dbbook_id) values (?,?,?,?,?,?,?,?,?,?,?,?,NULL)",
          i, title, lorem(random.Random(i + 40), 4), "Demo Audio", f"{year}-02-01", int(hours * 60), "English", round(3.8 + i * .15, 1), 120 + i * 33,
          year, slug(title), "")
        q("insert into dbaudiobook_authors (dbaudiobook_id, dbauthor_id, role, position) values (?,?,'author',0)", i, author + 1)
        q("insert into audiobooks (id, dbaudiobook_id, listname, quality_profile, rootpath, author_id, created_at, book_series_id) values (?,?,?,?,?,?,?,NULL)",
          i, i, "Listening", "Books", folder, author + 1, ago(45 - i * 5))
        for p in (1, 2):
            loc = os.path.join(folder, f"{title} - Part {p}.mp3")
            q("insert into audiobook_files (audiobook_id, dbaudiobook_id, location, filename, extension, format, quality_profile, file_size, bitrate, "
              "runtime_ms, track_number, disc_number) values (?,?,?,?,?,?,?,?,?,?,?,?)",
              i, i, loc, os.path.basename(loc), "mp3", "MP3", "Books", size_of(loc), 128, 10000, p, 1)
    for i, (title, author, year, genre) in enumerate(BOOKS, 1):
        folder = os.path.join(DATA, "books", AUTHORS[author], title)
        q("insert into dbbooks (id, title, description, publisher, publish_date, page_count, language, genres, dbauthor_id, average_rating, "
          "ratings_count, year, slug, cover_url, dbbook_series_id) values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,NULL)",
          i, title, lorem(random.Random(i + 60), 4), "Lantern House", f"{year}-09-01", 180 + i * 23, "en", genre, author + 1,
          round(3.6 + i * .1, 1), 80 + i * 17, year, slug(title), "")
        q("insert into books (id, dbbook_id, listname, quality_profile, rootpath, author_id, created_at, book_series_id) values (?,?,?,?,?,?,?,NULL)",
          i, i, "Reading", "Books", folder, author + 1, ago(35 - i * 3))
        loc = os.path.join(folder, f"{title}.epub")
        q("insert into book_files (book_id, dbbook_id, location, filename, extension, format, quality_profile, file_size) values (?,?,?,?,?,?,?,?)",
          i, i, loc, os.path.basename(loc), "epub", "EPUB", "Books", size_of(loc))

    # Comics.
    for i, (series, number, year, pub) in enumerate(COMICS, 1):
        loc = os.path.join(DATA, "comics", series, f"{series} {number:03d} ({year}).cbz")
        q("insert into dbcomics (id, title, series_name, number, unit, kind, description, publisher, page_count, language, genres, year, slug, cover_url, publish_date) "
          "values (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", i, f"{series} #{number}", series, str(number), "issue", "comic",
          lorem(random.Random(i + 90), 3), pub, 8, "en", "Adventure", year, slug(series), "", f"{year}-0{number + 2}-15")
        q("insert into comics (id, dbcomic_id, listname, quality_profile, rootpath, created_at) values (?,?,?,?,?,?)",
          i, i, "Pull list", "Books", os.path.dirname(loc), ago(25 - i * 2))
        q("insert into comic_files (comic_id, dbcomic_id, location, filename, extension, format, quality_profile, file_size, page_count) values (?,?,?,?,?,?,?,?,?)",
          i, i, loc, os.path.basename(loc), "cbz", "CBZ", "Books", size_of(loc), 8)

    # Accounts, requests, messages.
    users = [("anna", "user", "movie_Movies,serie_Series,music_Music,book_Books", "anna@example.org", 3),
             ("ben", "requestinguser", "movie_Movies,serie_Series", "ben@example.org", 12),
             ("carla", "searchinguser", "movie_Movies,serie_Series,audiobook_Audiobooks,comic_Comics", "carla@example.org", 30),
             ("dario", "user", "music_Music", "", 90)]
    for name, role, groups, email, login in users:
        q("insert into users (username, password_hash, role, media_groups, email, last_login, settings, features) values (?,?,?,?,?,?,?,?)",
          name, "$2a$10$abcdefghijklmnopqrstuuJ3Y9zFqGQm6s2a1d2f3g4h5j6k7l8m9", role, groups, email, ago(login),
          json.dumps({"suggestions": "1"}), "request" if role == "requestinguser" else "")
    q("insert into users (username, password_hash, role, email, settings, features) values (?,?,?,?,?,?)",
      "eve", "", "pending", "eve@example.org", json.dumps({"request_name": "Eve Example", "request_reason": "Friend of Anna"}), "")
    for k, (user, kind, entry, title, status, year) in enumerate([
            ("ben", "movie", 13, "Harvest Moon Café", "open", 2026), ("ben", "movie", 14, "Under a Paper Sky", "approved", 2026),
            ("anna", "series", 2, "The Bakery on Elm Street", "open", 2019), ("carla", "movie", 6, "Neon Tides", "done", 2024)]):
        q("insert into media_requests (username, kind, entry_id, listname, title, status, year, created_at) values (?,?,?,?,?,?,?,?)",
          user, kind, entry, "Watchlist" if kind == "movie" else "Shows", title, status, year, ago(5 - k))
    q("insert into contact_messages (username, reason, message, created_at, done) values (?,?,?,?,0)",
      "anna", "problem", "The German audio track of Glass Harbor is missing.", ago(1))
    q("insert into user_notifications (username, title, message, link, created_at) values (?,?,?,?,?)",
      "admin", "Account request", "Eve Example (eve@example.org) asks for the account eve: Friend of Anna",
      "/api/admin/inbox#inbox-accounts", ago(0, 3))

    # The admin's viewing: watched, one in progress (Continue), Next up.
    for f, completion, plays, days in [(1, 1, 2, 9), (3, 1, 1, 7), (5, 1, 1, 6), (7, 1, 1, 4), (9, 1, 3, 3), (4, .42, 1, 1)]:
        title = MOVIES[f - 1][0]
        q("insert into play_history (username, kind, file_id, title, position, duration, completion, plays, started_at, updated_at) values (?,?,?,?,?,?,?,?,?,?)",
          "admin", "movie", f, title, 6 * completion, 6, completion, plays, ago(days), ago(days))
    for fid in (1, 2, 3):
        q("insert into play_history (username, kind, file_id, title, position, duration, completion, plays, started_at, updated_at) values (?,?,?,?,?,?,?,?,?,?)",
          "admin", "episode", fid, "", 6, 6, 1, 1, ago(2), ago(2))
    for kind, item, stars in [("movie", 1, 5), ("movie", 5, 4), ("movie", 9, 5), ("movie", 3, 2), ("person", 5001, 5)]:
        q("insert into ratings (username, kind, item_id, rating) values (?,?,?,?)", "admin", kind, item, stars)

    q("insert into playlists (id, username, name, shared) values (1, 'admin', 'Road Trip', 1)")
    for pos, tid in enumerate((1, 8, 14, 20, 27, 33), 1):
        album = (tid - 1) // 6 + 1
        q("insert into playlist_items (playlist_id, kind, entry_id, item_id, title, position) values (1,'track',?,?,?,?)",
          album, tid, track_title(album, (tid - 1) % 6 + 1), pos)

    # Jobs of the last days (statistics, dashboard).
    for d in range(14):
        for job, cat, mins in [("searchmissingfull", "movie", 4), ("feeds", "series", 2), ("rss", "movie", 1), ("datafull", "music", 6)]:
            start = now - dt.timedelta(days=d, hours=(d * 5) % 24)
            q("insert into job_histories (job_type, job_category, job_group, started, ended, created_at) values (?,?,?,?,?,?)",
              job, cat, "Movies" if cat == "movie" else cat.capitalize(), start.strftime("%Y-%m-%d %H:%M:%S"),
              (start + dt.timedelta(minutes=mins)).strftime("%Y-%m-%d %H:%M:%S"), start.strftime("%Y-%m-%d %H:%M:%S"))

    c.commit()
    c.close()


# Where the demo photos were taken (for the photo map): the event's place,
# a few hundred metres apart per picture.
PHOTO_PLACES = {
    "Summer at the Lake": (45.7630, 10.8090, "Malcesine", "Italia"),
    "Mountain Hike": (46.0207, 7.7491, "Zermatt", "Schweiz/Suisse/Svizzera/Svizra"),
    "Spring Garden": (52.4553, 13.3050, "Berlin", "Deutschland"),
    "Coast Trip": (37.1020, -8.6740, "Lagos", "Portugal"),
}


def photo_position(event, k):
    lat, lon, _place, _country = PHOTO_PLACES[event]
    return lat + 0.003 * k, lon + 0.004 * (k % 3)


def gps_ifd(lat, lon):
    def dms(v):
        v = abs(v)
        d = int(v)
        m = int((v - d) * 60)
        return (float(d), float(m), round(((v - d) * 60 - m) * 60, 4))
    return {1: "N" if lat >= 0 else "S", 2: dms(lat), 3: "E" if lon >= 0 else "W", 4: dms(lon)}


def after_scan():
    """The games' box art and details: the scan finds box art only in eXo
    collections and the metadata services need keys. The photos' place
    names."""
    c = sqlite3.connect(DB)
    # Place names: the demo doesn't ask Nominatim (photo_place_lookup).
    for event, (_lat, _lon, place, country) in PHOTO_PLACES.items():
        c.execute("update pictures set place = ?, country = ? where latitude is not null and folder like ?",
                  (place, country, "%" + event))
    genres = ["Platform", "Racing", "Puzzle", "Adventure", "Role-playing"]
    for k, (system, title, _ext) in enumerate(GAMES):
        name = title.replace(" (Demo)", "")
        art = f"{DATA}/games/Images/{PLATFORMS[system]}/Box - Front/{title}.png"
        c.execute("update games set cover = ?, year = ?, genres = ?, summary = ?, age_rating = ?, age_min = ? where title = ?",
                  (art, 1988 + k * 2, genres[k % len(genres)], lorem(random.Random(k + 200), 3), "PEGI 7", 7, name))
    c.commit()
    c.close()


if __name__ == "__main__":
    if "--after-scan" in sys.argv:
        after_scan()
        print("games updated")
        sys.exit(0)
    if "--db-only" not in sys.argv:
        make_media()
    make_db()
    print("demo library ready")
