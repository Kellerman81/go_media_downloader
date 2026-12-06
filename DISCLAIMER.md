# Responsible use

go_media_downloader is a hobby project, made for experimenting and for
organizing your own media library at home. It is provided **as is**, without
warranty of any kind (see the [LICENSE](LICENSE), GNU AGPL v3, sections 15
and 16).

## What the software does - and doesn't

- It **hosts no media and links to none.** It ships no indexers, trackers,
  lists or keys. Everything it searches, downloads or reads comes from
  services and sources **you** configure.
- It automates what you could do by hand: ask metadata services about
  titles, ask the indexers you added for releases, hand results to your own
  download client, and sort files into your library.
- What you search for, download, keep or share with it is your decision and
  your responsibility. The author has no knowledge of or control over how
  the software is used, and accepts no liability for it.

## Use services by their rules

Every external service has terms of use. By entering a key or an account
for a service you agree to its terms - read them, and keep to them:

| Service | What to watch |
|---|---|
| TMDb | API terms of use; attribution; your own API key; rate limits |
| TheTVDB | API terms; a subscription for some data; your own key |
| Trakt | API terms; your own client ID; 1,000 calls per 5 minutes |
| OMDb | Free keys allow 1,000 calls a day |
| IMDb datasets (`init_imdb`) | For **personal and non-commercial use only** (IMDb's dataset license) |
| MusicBrainz | At most 1 call per second; a meaningful User-Agent |
| Audible, Audnex, Open Library, Google Books, Deezer, iTunes, Last.fm, Discogs, LRCLIB, Comic Vine, AniList, IGDB, ScreenScraper, ... | Their own API terms and limits; some need your own account or key |
| Plex, Jellyfin, Emby | Your own servers and accounts |

- Use **your own** API keys and accounts. Don't share keys, and don't pass
  your instance's services on to others as a public service.
- Keep the **rate limits**: the request limits in the general settings (the
  setup wizard suggests values below what each service allows) and the
  indexers' `limiter_calls` / `limiter_calls_daily`. Lower them when a service
  asks you to.
- Don't scrape services that forbid it. The site scrapers (lists from web
  pages, charts, ...) are only for sites whose terms allow it - check before
  you enable one.

## Indexers, trackers and downloads

- Indexers and trackers have their own rules: API limits, download limits,
  ratio and seeding requirements, rules about automation. Follow them; many
  ban accounts that don't.
- Only download what you have the right to download. Copyright law differs
  from country to country - knowing and following the law that applies to
  you is up to you.
- Respect the privacy and the rights of the people you share your library
  with (accounts, share links, the apps).

## Experimental features

Some features are new or experimental (AI services for photos and
karaoke, Whisper speech recognition, exports with `mode = "sync"`, which
removes entries from a target list). Try them on test data first, keep
backups (Database Maintenance, the scheduled database backup), and expect
that a feature may change.

## Questions and problems

See [CONTRIBUTING.md](CONTRIBUTING.md) for how to report a problem or ask
for a feature.
