package api

import (
	"context"
	"fmt"
	"os/exec"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/cloudbackup"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scheduler"
	"github.com/robfig/cron/v3"
)

// The config check's checks of single settings: templates, regexes,
// schedules, keys of the switched-on services, and the required fields of
// indexers, download clients, notifications, qualities and paths.

// configPage is the config page of a section.
func configPage(section string) string { return logger.JoinStrings("/admin/config/", section) }

// checkTemplates parses the naming templates of the media groups and the
// title and message templates of their notifications.
func checkTemplates() []configFinding {
	var out []configFinding

	cfgps := configCheckGroups()
	for cfgpIndex := range cfgps {
		cfgp := cfgps[cfgpIndex]
		if cfgp.Naming != "" {
			if err := logger.CheckTemplate(cfgp.Naming); err != nil {
				out = append(out, configFinding{
					Area:    "Templates",
					Level:   checkError,
					Subject: logger.JoinStrings(cfgp.NamePrefix, " naming"),
					Fix:     configPage("media"),
					Message: logger.JoinStrings(
						"The naming template doesn't parse, files can't be sorted in: ",
						err.Error(),
					),
				})
			}
		}

		for notificationIndex := range cfgp.Notification {
			n := &cfgp.Notification[notificationIndex]
			for field, text := range map[string]string{"title": n.Title, "message": n.Message} {
				if text == "" {
					continue
				}

				if err := logger.CheckTemplate(text); err != nil {
					out = append(out, configFinding{
						Area:  "Templates",
						Level: checkError,
						Subject: logger.JoinStrings(
							cfgp.NamePrefix,
							" notification ",
							n.Event,
							" ",
							field,
						),
						Fix: configPage("media"),
						Message: logger.JoinStrings(
							"The ",
							field,
							" template doesn't parse, the notification isn't sent: ",
							err.Error(),
						),
					})
				}
			}
		}
	}

	return out
}

// checkRegexes compiles the [[regex]] entries: a broken one stops the
// searches that use it.
func checkRegexes() []configFinding {
	var out []configFinding

	items := config.GetSettingsRegexAll()
	for itemIndex := range items {
		r := items[itemIndex]
		for kind, list := range map[string][]string{"required": r.Required, "rejected": r.Rejected} {
			for listIndex := range list {
				expr := list[listIndex]
				if _, err := regexp.Compile(expr); err != nil {
					out = append(out, configFinding{
						Area:    "Regex",
						Level:   checkError,
						Subject: logger.JoinStrings(r.Name, " (", kind, ")"),
						Fix:     configPage("regex"),
						Message: logger.JoinStrings(
							expr,
							": not a valid regular expression (",
							err.Error(),
							").",
						),
					})
				}
			}
		}
	}

	return out
}

// configCronParser accepts what the worker schedulers accept (worker.go).
var configCronParser = cron.NewParser(
	cron.SecondOptional | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor,
)

// checkSchedulers checks every interval_* and cron_* of the [[scheduler]]
// entries: a bad one leaves its job unscheduled.
func checkSchedulers() []configFinding {
	var out []configFinding

	items := config.GetSettingsSchedulerAll()
	for itemIndex := range items {
		s := items[itemIndex]
		v := reflect.ValueOf(s)
		t := v.Type()

		for numFieldIndex := range t.NumField() {
			f := t.Field(numFieldIndex)
			if f.Type.Kind() != reflect.String {
				continue
			}

			val := strings.TrimSpace(v.Field(numFieldIndex).String())
			key, _, _ := strings.Cut(f.Tag.Get("toml"), ",")

			if val == "" {
				continue
			}

			var err error

			switch {
			case strings.HasPrefix(f.Name, "Interval"):
				err = scheduler.ValidInterval(val)
			case strings.HasPrefix(f.Name, "Cron"):
				_, err = configCronParser.Parse(val)
			default:
				continue
			}

			if err != nil {
				out = append(out, configFinding{
					Area:    "Scheduler",
					Level:   checkError,
					Subject: logger.JoinStrings(s.Name, " ", key),
					Fix:     configPage("scheduler"),
					Message: logger.JoinStrings(
						val,
						": the job isn't scheduled (",
						err.Error(),
						").",
					),
				})
			}
		}
	}

	return out
}

// checkProviderKeys reports services switched on in [general] without the
// key or address they need.
func checkProviderKeys() []configFinding {
	g := config.GetSettingsGeneral()

	var out []configFinding

	add := func(level, subject, msg string) {
		out = append(
			out,
			configFinding{
				Area:    "Services",
				Level:   level,
				Subject: subject,
				Message: msg,
				Fix:     configPage("general"),
			},
		)
	}

	need := func(subject, key string, have bool, switches map[string]bool) {
		if have {
			return
		}

		var on []string

		for name, set := range switches {
			if set {
				on = append(on, name)
			}
		}

		if len(on) == 0 {
			return
		}

		slices.Sort(on)
		add(
			checkError,
			subject,
			logger.JoinStrings(
				logger.JoinStringsSep(on, ", "),
				" is on but ",
				key,
				" is empty: that source isn't asked.",
			),
		)
	}

	need("TMDb", "themoviedb_apikey", g.TheMovieDBApiKey != "", map[string]bool{
		"movie_meta_source_tmdb":                 g.MovieMetaSourceTmdb,
		"serie_meta_source_tmdb":                 g.SerieMetaSourceTmdb,
		"movie_alternate_title_meta_source_tmdb": g.MovieAlternateTitleMetaSourceTmdb,
	})
	need("OMDb", "omdb_apikey", g.OmdbAPIKey != "", map[string]bool{
		"movie_meta_source_omdb": g.MovieMetaSourceOmdb,
	})
	need("Trakt", "trakt_client_id", g.TraktClientID != "", map[string]bool{
		"movie_meta_source_trakt":                 g.MovieMetaSourceTrakt,
		"serie_meta_source_trakt":                 g.SerieMetaSourceTrakt,
		"movie_alternate_title_meta_source_trakt": g.MovieAlternateTitleMetaSourceTrakt,
		"serie_alternate_title_meta_source_trakt": g.SerieAlternateTitleMetaSourceTrakt,
	})
	need(
		"Plex",
		"plex_server_url / plex_token",
		g.PlexServerURL != "" && g.PlexToken != "",
		map[string]bool{
			"movie_meta_source_plex": g.MovieMetaSourcePlex,
			"serie_meta_source_plex": g.SerieMetaSourcePlex,
		},
	)
	need(
		"Jellyfin",
		"jellyfin_server_url / jellyfin_token",
		g.JellyfinServerURL != "" && g.JellyfinToken != "",
		map[string]bool{
			"movie_meta_source_jellyfin": g.MovieMetaSourceJellyfin,
			"serie_meta_source_jellyfin": g.SerieMetaSourceJellyfin,
		},
	)

	music := slices.ContainsFunc(
		configCheckGroups(),
		func(c *config.MediaTypeConfig) bool { return c.IsType == config.MediaTypeMusic },
	)
	if music {
		srcs := []struct{ name, key, value string }{
			{"lastfm", "lastfm_apikey", g.LastFMAPIKey},
			{"acoustid", "acoustid_apikey", g.AcoustIDAPIKey},
			{"discogs", "discogs_token", g.DiscogsToken},
		}
		for sourceIndex := range srcs {
			src := srcs[sourceIndex]
			if src.value == "" &&
				slices.ContainsFunc(
					g.MusicMetaSourcePriority,
					func(s string) bool { return strings.EqualFold(s, src.name) },
				) {
				add(
					checkWarning,
					src.name,
					logger.JoinStrings(
						src.name,
						" is in music_meta_source_priority but ",
						src.key,
						" is empty: it is skipped.",
					),
				)
			}
		}

		if g.LastFMAPIKey == "" {
			groups := configCheckGroups()
			for i := range groups {
				for l := range groups[i].Lists {
					list := &groups[i].Lists[l]
					if list.Enabled && list.CfgList != nil && list.CfgList.Enabled &&
						strings.EqualFold(list.CfgList.ListType, "lastfmtopartists") {
						add(checkError, list.Name, logger.JoinStrings(
							"The list ", list.Name, " of ", groups[i].Name,
							" needs lastfm_apikey, which is empty: its import fails each time. Set the key or disable the list.",
						))
					}
				}
			}
		}
	}

	movies := slices.ContainsFunc(
		configCheckGroups(),
		func(c *config.MediaTypeConfig) bool { return c.IsType == config.MediaTypeMovie },
	)
	if movies {
		switches := map[string]bool{
			"imdb":     g.MovieMetaSourceImdb,
			"tmdb":     g.MovieMetaSourceTmdb,
			"omdb":     g.MovieMetaSourceOmdb,
			"trakt":    g.MovieMetaSourceTrakt,
			"plex":     g.MovieMetaSourcePlex,
			"jellyfin": g.MovieMetaSourceJellyfin,
		}
		lists := []struct {
			key, what string
			sources   []string
		}{
			{
				"movie_meta_source_priority",
				"no movie details are fetched",
				g.MovieMetaSourcePriority,
			},
			{
				"movie_rss_meta_source_priority",
				"RSS titles can't be identified",
				g.MovieRSSMetaSourcePriority,
			},
			{
				"movie_parse_meta_source_priority",
				"file names can't be identified",
				g.MovieParseMetaSourcePriority,
			},
		}

		for listIndex := range lists {
			list := lists[listIndex]
			// Empty RSS and parse lists mean imdb, tmdb, omdb.
			if len(list.sources) == 0 {
				list.sources = []string{"imdb", "tmdb", "omdb"}
			}

			if !slices.ContainsFunc(list.sources, func(s string) bool {
				return switches[strings.ToLower(strings.TrimSpace(s))]
			}) {
				add(
					checkWarning,
					list.key,
					logger.JoinStrings(
						"every source in ",
						list.key,
						" has its movie_meta_source_* switch off: ",
						list.what,
						".",
					),
				)
			}
		}
	}

	items := g.AudiobookMetaSourcePriority
	for itemIndex := range items {
		src := items[itemIndex]
		switch strings.ToLower(strings.TrimSpace(src)) {
		case "audible", "audnex", "openlibrary":
		default:
			add(
				checkWarning,
				"audiobook_meta_source_priority",
				logger.JoinStrings(
					"unknown source \"",
					src,
					"\" in audiobook_meta_source_priority (known: audible, audnex, openlibrary): it is ignored.",
				),
			)
		}
	}

	srvs := []struct{ name, url, token string }{
		{
			"Plex",
			g.PlexServerURL,
			g.PlexToken,
		},
		{"Jellyfin", g.JellyfinServerURL, g.JellyfinToken},
		{"Emby", g.EmbyServerURL, g.EmbyToken},
	}
	for srvIndex := range srvs {
		srv := srvs[srvIndex]
		if (srv.url == "") != (srv.token == "") {
			add(
				checkWarning,
				srv.name,
				"Only one of the server address and the token is set: the server isn't used.",
			)
		}
	}

	if g.RefreshMediaServers && g.PlexServerURL == "" && g.JellyfinServerURL == "" &&
		g.EmbyServerURL == "" {
		add(
			checkWarning,
			"Media servers",
			"refresh_media_servers is on but no Plex, Jellyfin or Emby server is set.",
		)
	}

	if g.OpenSubtitlesUser != "" && g.OpenSubtitlesAPIKey == "" {
		add(
			checkWarning,
			"OpenSubtitles",
			"opensubtitles_user is set but opensubtitles_api_key is empty: subtitles aren't downloaded.",
		)
	}

	if (g.IGDBClientID == "") != (g.IGDBClientSecret == "") {
		add(
			checkError,
			"IGDB",
			"IGDB needs both igdb_client_id and igdb_client_secret (a Twitch application).",
		)
	}

	if len(config.GetSettingsComicAll()) > 0 && g.ComicVineKey == "" {
		add(
			checkWarning,
			"Comic Vine",
			"Comic groups are configured but comicvine_apikey is empty: comics get their details from AniList only.",
		)
	}

	return out
}

// indexerMinDaily is the daily limit below which an indexer can't keep up
// with the searches.
const indexerMinDaily = 50

// checkIndexerSettings reports enabled indexers with missing connection
// settings or limits so low that searches stall.
func checkIndexerSettings() []configFinding {
	var out []configFinding

	inds := config.GetSettingsIndexerAll()
	for indIndex := range inds {
		ind := inds[indIndex]
		if !ind.Enabled {
			continue
		}

		add := func(level, msg string) {
			out = append(
				out,
				configFinding{
					Area:    "Indexers",
					Level:   level,
					Subject: ind.Name,
					Message: msg,
					Fix:     configPage("indexers"),
				},
			)
		}

		// An empty url is refused when the config loads.
		if !strings.HasPrefix(ind.URL, "http://") && !strings.HasPrefix(ind.URL, "https://") {
			add(
				checkError,
				logger.JoinStrings(ind.URL, ": the url must start with http:// or https://."),
			)
		}

		if ind.Apikey == "" && ind.Searchable(false) {
			add(checkWarning, "No apikey: most newznab and torznab indexers answer only with one.")
		}

		if ind.LimitercallsDaily > 0 && ind.LimitercallsDaily < indexerMinDaily {
			add(
				checkWarning,
				logger.JoinStrings(
					"limiter_calls_daily is ",
					strconv.Itoa(ind.LimitercallsDaily),
					": a search of all missing titles needs a call per title, so most of them wait until the next day.",
				),
			)
		}

		if ind.Limitercalls > 0 && ind.Limiterseconds > 0 &&
			float64(ind.Limiterseconds)/float64(ind.Limitercalls) > 30 {
			add(
				checkWarning,
				logger.JoinStrings("limiter_calls ", strconv.Itoa(
					ind.Limitercalls,
				), " per ", strconv.Itoa(
					int(ind.Limiterseconds),
				), " seconds: less than one call every 30 seconds makes searches slow."),
			)
		}

		if ind.TimeoutSeconds > 0 && ind.TimeoutSeconds < 10 {
			add(
				checkWarning,
				logger.JoinStrings("timeout_seconds is ", strconv.Itoa(
					int(ind.TimeoutSeconds),
				), ": slow indexers answer later and count as failed."),
			)
		}

		if ind.MaxEntries > 0 && ind.MaxEntries < 25 {
			add(
				checkWarning,
				logger.JoinStrings("max_entries is ", strconv.Itoa(
					int(ind.MaxEntries),
				), ": a search sees only the newest releases."),
			)
		}
	}

	return out
}

// downloaderNeeds are the settings a download client type can't work
// without, besides the hostname.
var downloaderNeeds = map[string][]string{
	"sabnzbd":   {"password"}, // the API key
	"nzbvortex": {"password"},
	"tribler":   {"password"},
	"deluge":    {"password"},
}

// checkDownloaderSettings reports enabled download clients with missing
// connection settings.
func checkDownloaderSettings() []configFinding {
	var out []configFinding

	types := providers.DownloadClientTypeNames()

	dls := config.GetSettingsDownloaderAll()
	for dlIndex := range dls {
		dl := dls[dlIndex]
		if !dl.Enabled {
			continue
		}

		add := func(level, msg string) {
			out = append(
				out,
				configFinding{
					Area:    "Download clients",
					Level:   level,
					Subject: dl.Name,
					Message: msg,
					Fix:     configPage("downloader"),
				},
			)
		}

		if !slices.Contains(types, dl.DlType) {
			add(checkError, logger.JoinStrings("Unknown type ", strconv.Quote(dl.DlType), "."))

			continue
		}

		if dl.DlType == "drone" {
			continue
		}

		if dl.Hostname == "" {
			add(checkError, "No hostname: the client can't be reached.")
		}

		items := downloaderNeeds[dl.DlType]
		for itemIndex := range items {
			f := items[itemIndex]
			if (f != "password" || dl.Password != "") && (f != "username" || dl.Username != "") {
				continue
			}

			msg := logger.JoinStrings("No ", f, ": ", dl.DlType, " refuses the connection.")
			if f == "password" && dl.DlType != "deluge" {
				msg = logger.JoinStrings(
					"No password: for ",
					dl.DlType,
					" it holds the API key.",
				)
			}

			add(checkError, msg)
		}

		if dl.DelugeMoveAfter && dl.DelugeMoveTo == "" {
			add(checkError, "deluge_move_after is on but deluge_move_to is empty.")
		}
	}

	return out
}

// checkNotificationSettings reports [[notification]] entries missing a
// field their type needs.
func checkNotificationSettings() []configFinding {
	var out []configFinding

	items := config.GetSettingsNotificationAll()
	for itemIndex := range items {
		n := items[itemIndex]

		var err error

		if n.NotificationType == "csv" {
			if n.Outputto == "" {
				err = fmt.Errorf("output_to: %w", providers.ErrNotificationField)
			}
		} else {
			err = providers.CheckNotificationFields(&n)
		}

		if err != nil {
			out = append(out, configFinding{
				Area:    "Notifications",
				Level:   checkError,
				Subject: logger.JoinStrings(n.Name, " (", n.NotificationType, ")"),
				Fix:     configPage("notifications"),
				Message: logger.JoinStrings("Not sent: ", strings.Replace(
					err.Error(),
					providers.ErrNotificationField.Error(),
					"empty",
					1,
				), "."),
			})
		}
	}

	return out
}

// checkQualitySettings reports qualities used by searching media groups
// without wanted values, cutoff, indexers or any ranking.
func checkQualitySettings() []configFinding {
	video := make(map[string]bool)
	used := make(map[string]bool)

	cfgps := configCheckGroups()
	for cfgpIndex := range cfgps {
		cfgp := cfgps[cfgpIndex]
		if cfgp.IsType == config.MediaTypePicture || cfgp.IsType == config.MediaTypeGame {
			continue
		}

		names := []string{cfgp.TemplateQuality}
		for listIndex := range cfgp.Lists {
			if cfgp.Lists[listIndex].Enabled {
				names = append(names, cfgp.Lists[listIndex].TemplateQuality)
			}
		}

		for nameIndex := range names {
			n := names[nameIndex]
			if n == "" {
				continue
			}

			used[n] = true
			video[n] = video[n] || cfgp.IsType == config.MediaTypeMovie ||
				cfgp.IsType == config.MediaTypeSeries
		}
	}

	var out []configFinding

	items := config.GetSettingsQualityAll()
	for itemIndex := range items {
		q := items[itemIndex]
		if !used[q.Name] {
			continue
		}

		add := func(level, msg string) {
			out = append(
				out,
				configFinding{
					Area:    "Qualities",
					Level:   level,
					Subject: q.Name,
					Message: msg,
					Fix:     configPage("quality"),
				},
			)
		}

		if len(q.Indexer) == 0 {
			add(checkError, "No indexer: the groups using it can't search.")
		}

		if !video[q.Name] {
			continue
		}

		if len(q.WantedResolution) == 0 {
			add(checkWarning, "wanted_resolution is empty: releases of every resolution are taken.")
		}

		if len(q.WantedQuality) == 0 {
			add(
				checkWarning,
				"wanted_quality is empty: releases of every source (also CAM, TS) are taken.",
			)
		}

		switch {
		case q.CutoffResolution == "" || q.CutoffQuality == "":
			add(
				checkWarning,
				"No cutoff_resolution / cutoff_quality: upgrades are searched without end.",
			)

		case len(q.WantedResolution) > 0 && !slices.ContainsFunc(q.WantedResolution, func(s string) bool { return strings.EqualFold(s, q.CutoffResolution) }):
			add(
				checkWarning,
				logger.JoinStrings(
					"cutoff_resolution ",
					q.CutoffResolution,
					" isn't in wanted_resolution: the cutoff is never reached.",
				),
			)

		case len(q.WantedQuality) > 0 && !slices.ContainsFunc(q.WantedQuality, func(s string) bool { return strings.EqualFold(s, q.CutoffQuality) }):
			add(
				checkWarning,
				logger.JoinStrings(
					"cutoff_quality ",
					q.CutoffQuality,
					" isn't in wanted_quality: the cutoff is never reached.",
				),
			)
		}

		if !q.UseForPriorityResolution && !q.UseForPriorityQuality && !q.UseForPriorityAudio &&
			!q.UseForPriorityCodec &&
			!q.UseForPriorityOther {
			add(
				checkWarning,
				"Every use_for_priority_* is off: releases aren't ranked, so upgrades are never found.",
			)
		}
	}

	return out
}

// pathExtensionKinds are the extension lists a path needs for the media
// types of the groups using it.
var pathExtensionKinds = map[uint]string{
	config.MediaTypeMovie:     "video",
	config.MediaTypeSeries:    "video",
	config.MediaTypeMusic:     "audio",
	config.MediaTypeAudiobook: "audio",
	config.MediaTypeBook:      "book",
}

var chmodPattern = regexp.MustCompile(`^[0-7]{3,4}$`)

// checkPathSettings reports paths whose switches lack the folder they need,
// unusable permissions, and missing extension lists for the media using
// them.
func checkPathSettings() []configFinding {
	kinds := make(map[string]map[string]bool)

	cfgps := configCheckGroups()
	for cfgpIndex := range cfgps {
		cfgp := cfgps[cfgpIndex]
		kind := pathExtensionKinds[cfgp.IsType]

		if kind == "" {
			continue
		}

		for dataIndex := range cfgp.Data {
			if kinds[cfgp.Data[dataIndex].TemplatePath] == nil {
				kinds[cfgp.Data[dataIndex].TemplatePath] = make(map[string]bool)
			}

			kinds[cfgp.Data[dataIndex].TemplatePath][kind] = true
		}

		for dataImportIndex := range cfgp.DataImport {
			if kinds[cfgp.DataImport[dataImportIndex].TemplatePath] == nil {
				kinds[cfgp.DataImport[dataImportIndex].TemplatePath] = make(map[string]bool)
			}

			kinds[cfgp.DataImport[dataImportIndex].TemplatePath][kind] = true
		}
	}

	var out []configFinding

	items := config.GetSettingsPathAll()
	for itemIndex := range items {
		p := items[itemIndex]
		add := func(level, msg string) {
			out = append(
				out,
				configFinding{
					Area:    "Paths",
					Level:   level,
					Subject: p.Name,
					Message: msg,
					Fix:     configPage("paths"),
				},
			)
		}

		if p.Usepresort && p.PresortFolderPath == "" {
			add(checkError, "use_presort is on but presort_folder_path is empty.")
		}

		if p.MoveReplaced && p.MoveReplacedTargetPath == "" {
			add(
				checkError,
				"move_replaced is on but move_replaced_target_path is empty: replaced files are deleted instead.",
			)
		}

		for key, v := range map[string]string{"set_chmod": p.SetChmod, "set_chmod_folder": p.SetChmodFolder} {
			if v != "" && !chmodPattern.MatchString(v) {
				add(
					checkError,
					logger.JoinStrings(key, " ", strconv.Quote(
						v,
					), " isn't 3 or 4 octal digits (like 0664): it is ignored."),
				)
			}
		}

		if p.MinSize > 0 && p.MaxSize > 0 && p.MinSize > p.MaxSize {
			add(checkError, "min_size is bigger than max_size: no release fits.")
		}

		for kind := range kinds[p.Name] {
			lists := map[string][2][]string{
				"video": {p.AllowedVideoExtensions, p.AllowedVideoExtensionsNoRename},
				"audio": {p.AllowedAudioExtensions, p.AllowedAudioExtensionsNoRename},
				"book":  {p.AllowedBookExtensions, p.AllowedBookExtensionsNoRename},
			}[kind]
			main, norename := lists[0], lists[1]

			if len(main) != 0 {
				continue
			}

			msg := logger.JoinStrings(
				"allowed_",
				kind,
				"_extensions is empty: every file in the folder (also .nfo, .jpg, .txt) is taken as ",
				kind,
				" and none is renamed.",
			)
			if len(norename) > 0 {
				msg = logger.JoinStrings(
					msg,
					" allowed_",
					kind,
					"_extensions_no_rename only counts with it.",
				)
			}

			add(checkWarning, msg)
		}
	}

	return out
}

// checkConversionSettings reports conversion templates (convert_video,
// convert_audio, convert_image) that don't exist and converted files the
// import path's extensions don't take.
func checkConversionSettings() []configFinding {
	var out []configFinding

	cfgps := configCheckGroups()
	for cfgpIndex := range cfgps {
		cfgp := cfgps[cfgpIndex]
		for dataImportIndex := range cfgp.DataImport {
			d := &cfgp.DataImport[dataImportIndex]
			add := func(level, msg string) {
				out = append(out, configFinding{
					Area:    "Media groups",
					Level:   level,
					Subject: logger.JoinStrings(cfgp.NamePrefix, " · ", d.TemplatePath),
					Message: msg,
					Fix:     configPage("media"),
				})
			}

			items := []struct{ key, value, kind string }{
				{"convert_video", d.ConvertVideo, convert.KindVideo},
				{"convert_audio", d.ConvertAudio, convert.KindAudio},
				{"convert_image", d.ConvertImage, convert.KindImage},
			}
			for itemIndex := range items {
				s := items[itemIndex]
				if s.value != "" && convert.Get(s.value, s.kind) == nil {
					add(
						checkError,
						logger.JoinStrings(s.key, " ", strconv.Quote(
							s.value,
						), " is no template (", logger.JoinStringsSep(
							convert.Names(s.kind),
							", ",
						), "): nothing is converted."),
					)
				}
			}

			p := d.CfgPath
			if p == nil || cfgp.IsType == config.MediaTypePicture {
				continue
			}

			if t := convert.Get(
				d.ConvertVideo,
				convert.KindVideo,
			); t != nil &&
				len(p.AllowedVideoExtensions) > 0 &&
				!slices.ContainsFunc(
					slices.Concat(p.AllowedVideoExtensions, p.AllowedVideoExtensionsNoRename),
					func(e string) bool { return sameExt(e, ".mkv") },
				) {
				add(
					checkWarning,
					logger.JoinStrings(
						"convert_video makes .mkv files, which allowed_video_extensions of path ",
						p.Name,
						" doesn't list: converted videos aren't organized.",
					),
				)
			}

			if t := convert.Get(
				d.ConvertAudio,
				convert.KindAudio,
			); t != nil &&
				len(p.AllowedAudioExtensions) > 0 &&
				!slices.ContainsFunc(
					slices.Concat(p.AllowedAudioExtensions, p.AllowedAudioExtensionsNoRename),
					func(e string) bool { return sameExt(e, t.Ext) },
				) {
				add(
					checkWarning,
					logger.JoinStrings(
						"convert_audio makes ",
						t.Ext,
						" files, which allowed_audio_extensions of path ",
						p.Name,
						" doesn't list: converted files aren't organized.",
					),
				)
			}
		}
	}

	return out
}

// checkBackupSettings reports enabled backup targets without media groups
// and a missing rclone.
func checkBackupSettings() []configFinding {
	var out []configFinding

	enabled := false

	items := config.GetSettingsBackupAll()
	for itemIndex := range items {
		t := items[itemIndex]
		if !t.Enabled {
			continue
		}

		enabled = true

		if len(t.MediaGroups) == 0 {
			out = append(out, configFinding{
				Area: "Backups", Level: checkWarning, Subject: t.Name, Fix: configPage("backup"),
				Message: "No media_groups: the target copies nothing.",
			})
		}
	}

	if enabled {
		if _, err := exec.LookPath(cloudbackup.Executable()); err != nil {
			out = append(out, configFinding{
				Area:    "Backups",
				Level:   checkError,
				Subject: "rclone",
				Fix:     configPage("general"),
				Message: logger.JoinStrings(
					cloudbackup.Executable(),
					" wasn't found: install rclone or set rclone_path; no file is copied.",
				),
			})
		}
	}

	return out
}

// sameExt compares extensions with or without their dot.
func sameExt(a, b string) bool {
	return strings.EqualFold(
		strings.TrimPrefix(strings.TrimSpace(a), "."),
		strings.TrimPrefix(b, "."),
	)
}

// checkGPUEncoder test-encodes with player_hwaccel's encoder (auto: each),
// as the player would use it.
func checkGPUEncoder(ctx context.Context) []configFinding {
	hw := config.GetSettingsGeneral().PlayerHWAccel
	if hw == "" || hw == "none" {
		return nil
	}

	f := configFinding{
		Area:    "Programs",
		Subject: logger.JoinStrings("GPU encoding (player_hwaccel ", hw, ")"),
		Fix:     configPage("general"),
	}

	if hw == "auto" {
		found, results := detectHWAccel(ctx)
		if found == "none" {
			var why []string

			names := hwEncoders
			for nameIndex := range names {
				name := names[nameIndex]

				why = append(why, logger.JoinStrings(name, ": ", results[name].Error()))
			}

			f.Level, f.Message = checkWarning, logger.JoinStrings(
				"No GPU encoder works, the CPU converts (",
				logger.JoinStringsSep(
					why,
					"; ",
				),
				").",
			)
		} else {
			f.Level, f.Message = checkOK, logger.JoinStrings(found, " works and is used.")
		}

		return []configFinding{f}
	}

	if err := testHWEncoder(ctx, hw); err != nil {
		f.Level, f.Message = checkError, logger.JoinStrings(
			hw,
			" doesn't work here, the CPU converts instead: ",
			err.Error(),
		)
	} else {
		f.Level, f.Message = checkOK, logger.JoinStrings(hw, " works.")
	}

	return []configFinding{f}
}

// checkSettingValues runs the checks of single settings; one that finds
// nothing says what it checked (an OK row), so the result shows that it ran.
func checkSettingValues() []configFinding {
	counts := settingCounts()

	var out []configFinding

	items := []struct {
		area, page string
		run        func() []configFinding
		ok         string
	}{
		{
			"Templates",
			"media",
			checkTemplates,
			fmt.Sprintf("%d naming and notification templates parse.", counts.templates),
		},
		{
			"Regex",
			"regex",
			checkRegexes,
			fmt.Sprintf(
				"%d expressions of %d [[regex]] entries compile.",
				counts.regexes,
				len(config.GetSettingsRegexAll()),
			),
		},
		{
			"Scheduler",
			"scheduler",
			checkSchedulers,
			fmt.Sprintf(
				"%d intervals and cron entries of %d schedulers can be used.",
				counts.schedules,
				len(config.GetSettingsSchedulerAll()),
			),
		},
		{
			"Services",
			"general",
			checkProviderKeys,
			"Every switched-on service has its key or server.",
		},
		{
			"Indexers",
			"indexers",
			checkIndexerSettings,
			fmt.Sprintf(
				"%d enabled indexers have their address, key and usable limits.",
				counts.indexers,
			),
		},
		{
			"Download clients",
			"downloader",
			checkDownloaderSettings,
			fmt.Sprintf(
				"%d enabled download clients have their connection settings.",
				counts.clients,
			),
		},
		{
			"Notifications",
			"notifications",
			checkNotificationSettings,
			fmt.Sprintf(
				"%d notifications have the fields their type needs.",
				len(config.GetSettingsNotificationAll()),
			),
		},
		{
			"Qualities",
			"quality",
			checkQualitySettings,
			fmt.Sprintf(
				"%d qualities used by media groups have indexers, wanted values, a cutoff and a ranking.",
				counts.qualities,
			),
		},
		{
			"Backups",
			"backup",
			checkBackupSettings,
			"Enabled backup targets have media groups and rclone is there.",
		},
		{
			"Conversion",
			"media",
			checkConversionSettings,
			"Conversion templates of the import paths exist and their files are taken.",
		},
		{
			"Paths",
			"paths",
			checkPathSettings,
			fmt.Sprintf(
				"%d paths: extensions, presort and move folders, permissions.",
				len(config.GetSettingsPathAll()),
			),
		},
	}
	for itemIndex := range items {
		c := items[itemIndex]
		found := c.run()

		if len(found) == 0 {
			found = []configFinding{
				{
					Area:    c.area,
					Level:   checkOK,
					Subject: "Settings",
					Message: c.ok,
					Fix:     configPage(c.page),
				},
			}
		}

		out = append(out, found...)
	}

	return out
}

type settingCount struct{ templates, regexes, schedules, indexers, clients, qualities int }

// settingCounts counts what the setting checks look at.
func settingCounts() settingCount {
	var n settingCount

	cfgps := configCheckGroups()
	for cfgpIndex := range cfgps {
		cfgp := cfgps[cfgpIndex]
		if cfgp.Naming != "" {
			n.templates++
		}

		for notificationIndex := range cfgp.Notification {
			n.templates += map[bool]int{true: 1}[cfgp.Notification[notificationIndex].Title != ""] + map[bool]int{true: 1}[cfgp.Notification[notificationIndex].Message != ""]
		}
	}

	items := config.GetSettingsRegexAll()
	for itemIndex := range items {
		r := items[itemIndex]

		n.regexes += len(r.Required) + len(r.Rejected)
	}

	scs := config.GetSettingsSchedulerAll()
	for scIndex := range scs {
		sc := scs[scIndex]
		v := reflect.ValueOf(sc)

		for numFieldIndex := range v.NumField() {
			name := v.Type().Field(numFieldIndex).Name
			if v.Field(numFieldIndex).Kind() == reflect.String &&
				v.Field(numFieldIndex).String() != "" &&
				(strings.HasPrefix(name, "Interval") || strings.HasPrefix(name, "Cron")) {
				n.schedules++
			}
		}
	}

	inds := config.GetSettingsIndexerAll()
	for indIndex := range inds {
		ind := inds[indIndex]
		if ind.Enabled {
			n.indexers++
		}
	}

	dls := config.GetSettingsDownloaderAll()
	for dlIndex := range dls {
		dl := dls[dlIndex]
		if dl.Enabled {
			n.clients++
		}
	}

	used := make(map[string]bool)

	values := configCheckGroups()
	for valueIndex := range values {
		cfgp := values[valueIndex]
		if cfgp.IsType == config.MediaTypePicture || cfgp.IsType == config.MediaTypeGame {
			continue
		}

		used[cfgp.TemplateQuality] = cfgp.TemplateQuality != ""
		for listIndex := range cfgp.Lists {
			if cfgp.Lists[listIndex].Enabled && cfgp.Lists[listIndex].TemplateQuality != "" {
				used[cfgp.Lists[listIndex].TemplateQuality] = true
			}
		}
	}

	for _, ok := range used {
		if ok {
			n.qualities++
		}
	}

	return n
}
