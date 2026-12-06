# Translations (multi-language support)

How the end-user pages are translated, how to add a language, and what every
code change has to keep in mind so the translations stay complete.

There are three independent parts:

1. **Page texts**: buttons, labels and messages of the pages. They come from
   `static/i18n/<language>.json`.
2. **Metadata texts**: titles, overviews and descriptions of movies, series,
   episodes, audiobooks and so on. They live in the database table
   `metadata_translations` (see [Metadata translations](#2-metadata-translations)).
3. **Mails and push messages to accounts**: templates per language (see
   [Mails and push messages](#3-mails-and-push-messages)).

All are in the account's language. The account picks it in the account
menu under *Language* (setting `lang`). With "Like the browser" the browser's
`Accept-Language` decides; if no language matches, the page is in English.
Mails and push messages, sent without a browser, use the browser language of
the account's last sign-in (setting `lang_seen`) in that case.

---

## 1. Page texts

### How it works

- **Go code marks a text** with `t("English text")`, or with
  `tf("Format %d", n)` for a text with values. The marks are invisible
  Unicode private-use characters (U+E000, U+E002, U+E001). HTML escaping
  and JSON leave them untouched.
- **JavaScript marks a text** with `_t('English text')`, or with
  `_tf('Format %s', value)`. Both functions are defined in every page head
  (`trJS` in `api/i18n.go`). In the browser they only fill in the values,
  because the server has already translated the text.
- **`i18nMiddleware`** (`api/i18n.go`) holds back every HTML, JSON and
  plain-text response and translates it as a whole before it's sent:
  - It replaces the marked texts. The innermost come first, so a format's
    value may itself be a marked text.
  - It rewrites the literals of `_t('…')` / `_tf('…'`.
  - It sets `<html lang="…">`.

  This is why render code never needs a language parameter: htmx fragments
  and fetch responses get translated the same way. Video streams, downloads
  and event streams pass through untouched.
- **The key of a text is its English wording.** A language file maps
  English → translation. A text without an entry stays English.

### The language files

```
static/i18n/de.json    German
static/i18n/en.json    English: every text mapped to itself, to change wordings
```

```json
{
	"name": "Deutsch",
	"texts": {
		"Play": "Abspielen",
		"%d of %d tracks missing": "%d von %d Titeln fehlen"
	}
}
```

- **Name and menu:** the file name is the language code (ISO 639-1).
  `name` is what the language menu shows.
- **`en.json`:** an entry that differs from its key changes the English
  wording on the pages. Entries equal to their key change nothing.
- **When the files are read:** once at startup (`loadLanguages` in
  `AddWebRoutes`). After editing a file, restart the app.
- **Entries the loader skips:** a broken file, or a translation that
  breaks the rules below. The skip is logged, and that text stays English.
- **Two copies, always identical:**
  - `pkg/main/static/i18n/`: the tests read this one, and so does the
    binary when run from `pkg/main`.
  - the repo-root `static/i18n/`: the Docker image ships this one.

  `TestCatalogs` fails if they differ, the same way the `schema/` folders
  must match.
- **Production:** the container mounts the host folder
  `/mnt/cache/docker_data/golang_ent` as `/app`. So `static/` comes from the
  host, not from the image. `sync_to_production.sh` copies `static/`
  (`i18n` included) there.

### Rules for a translation

- **No `'` `"` `\` `<` `>`.** A translation may end up inside JavaScript
  string literals and HTML attributes. Use `„…“` for quotes and `’` for
  apostrophes.
- **Keep the format verbs.** The same number of `%s` / `%d` / `%v` as the
  key. To change their order use `%[2]s … %[1]s`. All values are filled in
  as strings, so `%d` and `%s` behave the same.
- **Keep the leading and trailing spaces and separators** of the key
  (`" · Buffering…"` → `" · Puffert…"`). The code joins these pieces together.

### Adding a new language

1. Copy `pkg/main/static/i18n/en.json` to `pkg/main/static/i18n/<code>.json`,
   for example `fr.json`.
2. Set `"name"` to the language's own name, for example `"Français"`.
3. Translate the values. Starting from `en.json` keeps the file complete:
   values that are still English show as English. You can translate
   gradually and the tests stay green.
4. Copy the file to the repo-root `static/i18n/`.
5. Run the checks (from `pkg/main`):
   ```bash
   go test ./api -run 'TestCatalogs|TestLoadLanguages|TestI18n' -count=1
   ```
6. Restart. The language now appears in the account menu, and browsers
   asking for it get it under "Like the browser".

No Go code changes are needed for a new language.

Its mails and push messages stay English (the default templates) until it
has mail templates. Write them on Configuration → Mail Templates (choose the
language there; they are saved in `config/mail/`), or ship them with the
program as `pkg/main/providers/mailtemplates/<name>.<code>.tmpl` (see
section 3).

Also worth doing for a new language:

- **Audiobook descriptions:** if the language should also get them from
  Audible, add its marketplace to `audnexRegions` in
  `metadata/translations.go`.
- **Unknown language names:** `config.LanguageCode` maps names and
  three-letter codes (`"French"`, `"fre"`) to `fr`. If yours is missing,
  add it to `languageCodes` in `config/language.go`.

### Changing code: what to remember

**Every visible text on an end-user page must be marked, and every marked
text must be in every language file.** `TestCatalogsComplete` enforces the
second part: it reads every source file in `api/` (`trSourceFiles` in
`api/i18n_test.go`; only `i18n.go`, whose marks are examples in comments, is
skipped), extracts every `t("…")`, `tf("…"`, `_t('…')` and
`_tf('…'` literal, and fails for each one missing from a language file.

#### When you add or change a text

1. **Mark it** (`t`, `tf`, `_t`, `_tf`).
2. **Changing the English wording changes the key.** Rename the entry in
   *every* language file and update its translation. Otherwise that text
   falls back to English.
3. **Add the new entry** to `de.json` (translated), `en.json` (mapped to
   itself) and every other language file. Then copy them to the repo-root
   `static/i18n/`.
4. **Run `go test ./api -run TestCatalogs`.** It lists every text still
   missing, with its file.
5. **Removing a text?** Remove its entries too. The test doesn't complain
   about unused entries, so they would just pile up.

Adding many entries is easiest with a small script. It keeps the files
sorted, tab-indented and unescaped, the way the existing files are written:

```python
import json
new = {"English text": "Deutscher Text"}
for lang in ("de", "en"):
    p = f"pkg/main/static/i18n/{lang}.json"
    d = json.load(open(p, encoding="utf-8"))
    for k, v in new.items():
        d["texts"][k] = v if lang == "de" else k
    d = {"name": d["name"], "texts": dict(sorted(d["texts"].items()))}
    open(p, "w", encoding="utf-8").write(json.dumps(d, ensure_ascii=False, indent="\t") + "\n")
# then: cp pkg/main/static/i18n/*.json static/i18n/
```

#### How to mark

| Situation | Do | Don't |
|---|---|---|
| Text with values (Go) | `tf("%d of %d", have, total)` | `fmt.Sprintf(t("%d of %d"), …)`, `t("Part ") + name` |
| Text with values (JS) | `_tf('%s days ago', n)` | `n + _t(' days ago')`, `_t('Search ') + n + ' items'` |
| Singular and plural | two separate texts (`'Search 1 missing item?'` / `'Search %s missing items?'`) | one text built from pieces |
| Long text | one literal: `t("A long sentence.")` | `t("A long " + "sentence.")` (the test only sees literals) |
| JS literal | `_t('Can\'t play')` directly as the first argument | `_t(msg)`, `_t("double quoted")` (only single-quoted literals are rewritten) |
| Translated message from an error | `tf("Not changed: %s", t(err.Error()))`, plus add the error's text to the files yourself (the test can't see it) | — |
| Text from a URL parameter | translate only a known set (see `loginPage`) | `t(c.Query("error"))` |
| Dates in JS | `toLocaleDateString(document.documentElement.lang \|\| undefined, …)` (follows the page language) | `toLocaleDateString(undefined, …)` (follows the browser) |

#### Never mark

- **Values the code compares or stores:** status keys, filter ids,
  MusicBrainz release types, `data-*` values, CSS classes, URLs. Keep the
  value English and translate only its label. Example: `calendarStatusText`
  in `calendar_modals.go` maps the English status to `_t(...)` labels.
- **Log messages** (`logger…Msg(...)`). They would carry the invisible marks.
- **Texts stored in the database or sent elsewhere:** `NotifyUser`
  messages, mails, the iCal feed. Nothing translates them on the way out,
  so they would carry the marks. Mails and push messages are translated by
  their templates instead (section 3). Where a stored text must be in the
  account's language, translate it explicitly with
  `translateOutput([]byte(tf(...)), lang)`, as the answer to a contact
  message does (`api/users_contact.go`).
- **Go date layouts** (`"Jan 2, 2006"`). Month names from Go formatting
  stay English; that's a known gap.
- **Metadata from the database** (titles, overviews). These use
  `metadata_translations`, see below.

#### Other things that bite

- **Shadowed `t`:** in package `api`, a variable or parameter named `t`
  hides the `t()` function. Test functions that need `t()` name their
  parameter differently (`func TestX(test *testing.T)`). Loop variables
  named `t` were renamed for the same reason.
- **Handler tests see the marks:** a test that calls a handler directly
  (without the middleware) gets the marked output. Compare against
  `plain(output)` (`api/i18n_test.go`), which strips the marks into the
  English text.
- **New or split source files** need nothing extra: the check reads every
  file in `api/`, so moving code between files can't drop texts from it.
- **Where translation stops:** only the end-user pages are translated:
  Library, player, playlists, Calendar, Add Media, My Account, login, the
  shared layout and the notification bell. Admin pages may stay unmarked.
  Marking an admin text is harmless, but then it needs entries in the files
  like any other.
- **Content types:** the middleware only translates `text/html`,
  `application/json` and `text/plain`. Set the content type before writing
  marked text in another kind of response.

---

## 2. Metadata translations

### What exists

| Piece | Where |
|---|---|
| Table | `metadata_translations` (migration 43): `media_type`, `media_id`, `field`, `language`, `translation`, `manual` |
| Allowed types and fields | `database.TranslationFields` (`database/translations.go`) |
| Store / read | `SetTranslation` (fetched), `SetManualTranslation` (edited), `TranslationsIn`, `GetTranslations` |
| Fetching | `metadata/translations.go`: `TranslateMovie` (TMDB), `TranslateSerie` (TVDB: series and episodes), `TranslateAudiobook` (Audnex per marketplace) |
| Display | `api/translations.go`: `libTranslate`, `libTranslateEpisodes`, `translateCalendarEvents` |
| Editing by hand | database edit form of the metadata table, "Translations" card (`api/translations_edit.go`) |

**Table columns:**
- `media_type` is the metadata table without its plural s (`dbmovie`,
  `dbserie`, `dbserie_episode`, `dbaudiobook`, …).
- `language` is an ISO 639-1 code.

**Behaviour:**
- **Cleanup:** a delete trigger on every metadata table removes the row's
  translations.
- **Which languages are fetched:** the `metadata_language` of every media
  group of that type. Groups without one fetch nothing. The config stores
  codes (`de`); names (`German`) are rewritten to codes at startup.
- **What gets stored:** a translation that is empty, or equal to the stored
  text, is not stored. Rows with `manual = 1` are never overwritten by a
  refresh.
- **Display:** pages show the translation into the account's language,
  else the stored text.
- **The stored texts are always the source's default language** (English
  for TMDB, TVDB, Trakt), never a group's `metadata_language`. A series can
  be in groups with different languages; fetching in the importing group's
  language made its stored texts switch with every import, and the
  translation equal to the current text was then dropped.
- **File naming** uses the translation into the group's
  `metadata_language` for the movie title, series name and episode title
  (`translateNamingData` in `structure/structure.go`), else the stored text.

### When you change metadata code

- **A new place that inserts or refreshes a metadata row** (a new import
  path, a new refresh handler) must call the matching `Translate…` *after*
  the row is written. The function needs the row's id. The existing hooks
  are listed below; grep for `Translate` to find them all.

  | Type | Hooks |
  |---|---|
  | Movies | `Getmoviemetadata`, plus the movie refresh handlers in `api/rest_movies.go` and `api/config_metadata.go` |
  | Series | after `writeCollectedEpisodesToDB` in `importfeed/importfeed.go`, plus the series refresh handlers |
  | Audiobooks | after `updateDbaudiobook` (`importfeed/importfeed_v2.go`, `importfeed/album_processor.go`), plus the audiobook lookup in `api/config_metadata.go` |

- **A new page showing metadata texts** must run them through
  `database.TranslationsIn(mediaType, requestLanguage(c), ids)`, as
  `libTranslate` and `translateCalendarEvents` do.
- **A new translatable type or field:**
  1. Add it to `database.TranslationFields`.
  2. If it's a new metadata table, add a delete trigger in a new migration,
     following `000043_metadata_translations.up.sql`.
  3. Add it to the type filter of `metadata_translations` in
     `api/dbtable_filters.go`.
  4. Fetch it in `metadata/translations.go` if a source offers it.
- **Never fetch a stored text in a group's language.** Call the source with
  its default language and fetch the group languages as translations
  (`metadata/translations.go`).
- **Store only real translations.** A source that falls back to English
  must not be stored as the other language. The TVDB code checks the
  per-field `language` map; the Audnex code checks the edition's language.

---

## 3. Mails and push messages

### How it works

- **Templates, not marks.** Every mail to an account is a Go template with
  three parts: `{{define "subject"}}`, `{{define "text"}}` and
  `{{define "content"}}` (HTML). The HTML is framed by `layout.tmpl` (brand
  icon, name, subtitle, link to `public_url`). Code: `providers/mail_templates.go`.
- **Push messages** (Pushover, ntfy, Telegram: `user_push_notification`) are
  the same templates: the subject is the title, the text part the message.
  `.Push` is true while a push is rendered.
- **Which language:** `userLang` in `providers/user_notify.go`: the setting
  `lang`, else `lang_seen` (stored at sign-in by `RememberBrowserLang`, and at
  an account request for the approve/decline mail), else `en`. The language
  is passed to the template as `.Lang`.
- **Which template:** for a mail `<name>` in language `<code>`, the first that
  exists of:
  1. `config/mail/<name>.<code>.tmpl` (changed on the Mail Templates page),
  2. `providers/mailtemplates/<name>.<code>.tmpl` (shipped, embedded with
     `go:embed`),
  3. `config/mail/<name>.tmpl` (the changed default),
  4. `providers/mailtemplates/<name>.tmpl` (the shipped default, English).

  English has no own files: `en` uses the default. A changed template that
  fails to render falls back to the shipped one of the language (the mail
  still goes); for push, finally to the message's plain text.
- **Shipped languages:** English (the defaults) and German (`*.de.tmpl`, all
  mails but the layout, which has no words).

### The mails

| Template | Sent by | Fields besides the layout's |
|---|---|---|
| `account_approved`, `account_declined` | `api/account_register.go` (`MailUserNow`, `MailUser`) | `.User` `.Password` |
| `password_reset` | `api/auth_reset.go` | `.User` `.Password` `.Hours` |
| `request_approved`, `request_declined` | `api/requests.go` (`NotifyUserMail`) | `.Item` |
| `available` | `providers.RequestMediaArrived` | `.Item` |
| `report_reviewed`, `report_handled` | `api/library_files.go` | `.Item` (`.Searched`) |
| `message_answer` | `api/users_contact.go` | `.Answer` `.Question` |
| `account_request` (to the admins) | `api/account_register.go` | `.Name` `.Email` `.User` `.Reason` |
| `notification` | `NotifyUser` (anything without its own template) | — |

Every mail has `.Brand.Name` `.Brand.Subtitle` `.Brand.Icon` `.URL`
`.LoginURL` `.AccountURL` `.Lang` `.Push`; the messages also `.Title`
`.Message` `.Link` (the bell message's English texts and its page).

### When you change mail code

- **A new mail or message type:** add a template file
  `providers/mailtemplates/<name>.tmpl` **and** `<name>.de.tmpl` (and any
  other shipped language), add it to `MailKinds` with its fields, give
  `mailSample` example values for it, and send it with `MailUser` /
  `NotifyUserMail(…, "<name>", fields)`. Don't build the mail text in Go.
- **Write the sentences in the template from the fields** (`.Item`,
  `.Name`, …), not with `.Message`: `.Message` is the English text of the
  bell message. Only the generic `notification` template uses it.
- **No `t()` marks** in mail fields or templates: nothing translates them on
  the way out. Field values are inserted as they are (HTML-escaped in the
  HTML part by `html/template`).
- **Style the HTML inline** (`style="…"`); mail programs ignore most `<style>`.
- **A template change of wording** goes into every language's file of that
  mail. Changed templates in `config/mail/` are the admin's and are not
  touched by updates.
- **The sync scripts** copy `*.tmpl` under `pkg/` (`sync_to_production.sh`,
  `sync_to_github.sh`); the files must be there for the build.

---

## Checklist

**Before calling a change done** (from `pkg/main`):

```bash
go test ./api -run 'TestCatalogs|TestCatalogsComplete|TestLoadLanguages|TestI18n|TestTranslateOutput|TestMetadataTranslationsShown|TestTranslationsEditor' -count=1
go test ./database -run TestTranslations -count=1
go test ./providers -run 'TestMail|TestPushFromTemplates|TestNotifyUserMail|TestUserLang' -count=1
cmp static/i18n/de.json ../../static/i18n/de.json && cmp static/i18n/en.json ../../static/i18n/en.json
```

- [ ] Every new visible text on an end-user page is marked (`t`, `tf`, `_t`, `_tf`).
- [ ] No marks in logs, stored data, mails, iCal, compared values or Go date layouts.
- [ ] Each changed or new text has entries in every language file, and the copies in `pkg/main/static/i18n/` and `static/i18n/` match.
- [ ] Removed texts have their entries removed.
- [ ] A new metadata insert or refresh path calls its `Translate…` function after writing the row.
- [ ] A new or changed mail text has its template in every shipped language (`providers/mailtemplates/*.tmpl`, `*.de.tmpl`), with sentences from the fields, not `.Message`.
- [ ] Looked at the page with the language set to German, if the change is visible.
