# Reporting problems and requesting features

Most communication about go_media_downloader happens in the GitHub
project: <https://github.com/Kellerman81/go_media_downloader>.

Before you open an issue, please search the
[existing issues](https://github.com/Kellerman81/go_media_downloader/issues?q=is%3Aissue)
(open and closed) and the [wiki](https://github.com/Kellerman81/go_media_downloader/wiki) -
your question may be answered already.

## Report a problem (bug)

Open a [new issue](https://github.com/Kellerman81/go_media_downloader/issues/new?template=bug_report.md)
with the **Bug report** template and include:

1. **What happened and what you expected.** One problem per issue.
2. **How to reproduce it**, step by step (the page, the button, the job,
   the media group).
3. **Version**: the version or build shown at the bottom of the web
   interface, and how you run it (Docker image tag, binary, OS).
4. **Logs** from around the time it happened, from the Log Viewer
   (System → Log Viewer, *Download*) or the `logs/` folder:
   - `downloader.log` / `errors.log` for jobs, searches, downloads, imports;
   - `media_player.log`, `media_photos.log`, `media_books.log`,
     `media_games.log` for playing and viewing problems (they name the file).
5. **The relevant part of your config** (`config/config.toml`), if it
   matters.
6. For a wrong match or a wrongly parsed release: the **release or file
   name** and what it should have been (the Test Parsing and Match Tester
   pages under Testing show what the program sees).
7. **Config Check** results (System → Config Check), if a setting might
   be involved.

**Remove secrets before you post anything:** API keys, passwords, tokens,
the web API key, indexer and download client URLs with keys in them, and
personal paths or names you don't want public. Logs can contain URLs with
API keys - check them.

## Request a feature

Open a [new issue](https://github.com/Kellerman81/go_media_downloader/issues/new?template=feature_request.md) or a [new discussion](https://github.com/Kellerman81/go_media_downloader/discussions)
with the **Feature request** template:

- **What you want to do** and why - the problem, not only the solution you
  have in mind. A real example helps a lot.
- How you'd like it to work (pages, settings, what happens).
- What you do today instead, and any similar tool that does it.

Requests are welcome; there is no promise when or whether one is built -
this is a hobby project.

## Security problems

Don't post security problems (a way to get around the login, to read files
or data that should be hidden, ...) in a public issue. Use GitHub's
[private vulnerability reporting](https://github.com/Kellerman81/go_media_downloader/security/advisories/new)
of the repository instead.

## Code

Pull requests are welcome. For anything bigger than a small fix, open an
issue first to talk about the approach. Keep to the style of the code
around your change, and say how you tested it.

## Accounts of your server

If you use someone else's server (an account the admin made for you),
report problems to that admin - on **My Account → Messages → Contact the
admin** - not on GitHub.

Please also read [DISCLAIMER.md](DISCLAIMER.md) about responsible use.
