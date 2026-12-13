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
func configPage(section string) string { return "/admin/config/" + section }

// checkTemplates parses the naming templates of the media groups and the
// title and message templates of their notifications.
func checkTemplates() []configFinding {
	var out []configFinding

	for _, cfgp := range configCheckGroups() {
		if cfgp.Naming != "" {
			if err := logger.CheckTemplate(cfgp.Naming); err != nil {
				out = append(out, configFinding{
					Area:    "Templates",
					Level:   checkError,
					Subject: cfgp.NamePrefix + " naming",
					Fix:     configPage("media"),
					Message: "The naming template doesn't parse, files can't be sorted in: " + err.Error(),
				})
			}
		}

		for i := range cfgp.Notification {
			n := &cfgp.Notification[i]
			for field, text := range map[string]string{"title": n.Title, "message": n.Message} {
				if text == "" {
					continue
				}

				if err := logger.CheckTemplate(text); err != nil {
					out = append(out, configFinding{
						Area:    "Templates",
						Level:   checkError,
						Subject: cfgp.NamePrefix + " notification " + n.Event + " " + field,
						Fix:     configPage("media"),
						Message: "The " + field + " template doesn't parse, the notification isn't sent: " + err.Error(),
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

	for _, r := range config.GetSettingsRegexAll() {
		for kind, list := range map[string][]string{"required": r.Required, "rejected": r.Rejected} {
			for _, expr := range list {
				if _, err := regexp.Compile(expr); err != nil {
					out = append(out, configFinding{
						Area:    "Regex",
						Level:   checkError,
						Subject: r.Name + " (" + kind + ")",
						Fix:     configPage("regex"),
						Message: expr + ": not a valid regular expression (" + err.Error() + ").",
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

	for _, s := range config.GetSettingsSchedulerAll() {
		v := reflect.ValueOf(s)
		t := v.Type()

		for i := range t.NumField() {
			f := t.Field(i)
			if f.Type.Kind() != reflect.String {
				continue
			}

			val := strings.TrimSpace(v.Field(i).String())
			key := strings.Split(f.Tag.Get("toml"), ",")[0]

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
					Subject: s.Name + " " + key,
					Fix:     configPage("scheduler"),
					Message: val + ": the job isn't scheduled (" + err.Error() + ").",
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
			strings.Join(on, ", ")+" is on but "+key+" is empty: that source isn't asked.",
		)
	}

	need("TMDb", "themoviedb_apikey", g.TheMovieDBApiKey != "", map[string]bool{
		"movie_meta_source_tmdb":                 g.MovieMetaSourceTmdb,
		"serie_meta_source_tmdb":                 g.SerieMetaSourceTmdb,
		"movie_alternate_title_meta_source_tmdb": g.MovieAlternateTitleMetaSourceTmdb,
	})
	need("OMDb", "omdb_apikey", g.OmdbAPIKey != "", map[string]bool{
		"movie_alternate_title_meta_source_omdb": g.MovieAlternateTitleMetaSourceOmdb,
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
		for _, src := range []struct{ name, key, value string }{
			{"lastfm", "lastfm_apikey", g.LastFMAPIKey},
			{"acoustid", "acoustid_apikey", g.AcoustIDAPIKey},
			{"discogs", "discogs_token", g.DiscogsToken},
		} {
			if src.value == "" &&
				slices.ContainsFunc(
					g.MusicMetaSourcePriority,
					func(s string) bool { return strings.EqualFold(s, src.name) },
				) {
				add(
					checkWarning,
					src.name,
					src.name+" is in music_meta_source_priority but "+src.key+" is empty: it is skipped.",
				)
			}
		}
	}

	for _, srv := range []struct{ name, url, token string }{
		{"Plex", g.PlexServerURL, g.PlexToken}, {"Jellyfin", g.JellyfinServerURL, g.JellyfinToken}, {"Emby", g.EmbyServerURL, g.EmbyToken},
	} {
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

	for _, ind := range config.GetSettingsIndexerAll() {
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
			add(checkError, ind.URL+": the url must start with http:// or https://.")
		}

		if ind.Apikey == "" && strings.EqualFold(ind.IndexerType, "newznab") {
			add(checkWarning, "No apikey: most newznab indexers answer only with one.")
		}

		if ind.LimitercallsDaily > 0 && ind.LimitercallsDaily < indexerMinDaily {
			add(checkWarning, "limiter_calls_daily is "+strconv.Itoa(ind.LimitercallsDaily)+
				": a search of all missing titles needs a call per title, so most of them wait until the next day.")
		}

		if ind.Limitercalls > 0 && ind.Limiterseconds > 0 &&
			float64(ind.Limiterseconds)/float64(ind.Limitercalls) > 30 {
			add(
				checkWarning,
				"limiter_calls "+strconv.Itoa(
					ind.Limitercalls,
				)+" per "+strconv.Itoa(
					int(ind.Limiterseconds),
				)+
					" seconds: less than one call every 30 seconds makes searches slow.",
			)
		}

		if ind.TimeoutSeconds > 0 && ind.TimeoutSeconds < 10 {
			add(
				checkWarning,
				"timeout_seconds is "+strconv.Itoa(
					int(ind.TimeoutSeconds),
				)+": slow indexers answer later and count as failed.",
			)
		}

		if ind.MaxEntries > 0 && ind.MaxEntries < 25 {
			add(
				checkWarning,
				"max_entries is "+strconv.Itoa(
					int(ind.MaxEntries),
				)+": a search sees only the newest releases.",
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

	for _, dl := range config.GetSettingsDownloaderAll() {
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
			add(checkError, "Unknown type "+strconv.Quote(dl.DlType)+".")

			continue
		}

		if dl.DlType == "drone" {
			continue
		}

		if dl.Hostname == "" {
			add(checkError, "No hostname: the client can't be reached.")
		}

		for _, f := range downloaderNeeds[dl.DlType] {
			if (f == "password" && dl.Password == "") || (f == "username" && dl.Username == "") {
				msg := "No " + f + ": " + dl.DlType + " refuses the connection."
				if f == "password" && dl.DlType != "deluge" {
					msg = "No password: for " + dl.DlType + " it holds the API key."
				}

				add(checkError, msg)
			}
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

	for _, n := range config.GetSettingsNotificationAll() {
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
				Subject: n.Name + " (" + n.NotificationType + ")",
				Fix:     configPage("notifications"),
				Message: "Not sent: " + strings.Replace(
					err.Error(),
					providers.ErrNotificationField.Error(),
					"empty",
					1,
				) + ".",
			})
		}
	}

	return out
}

// checkQualitySettings reports qualities used by searching media groups
// without wanted values, cutoff, indexers or any ranking.
func checkQualitySettings() []configFinding {
	video := map[string]bool{}
	used := map[string]bool{}

	for _, cfgp := range configCheckGroups() {
		if cfgp.IsType == config.MediaTypePicture || cfgp.IsType == config.MediaTypeGame {
			continue
		}

		names := []string{cfgp.TemplateQuality}
		for i := range cfgp.Lists {
			if cfgp.Lists[i].Enabled {
				names = append(names, cfgp.Lists[i].TemplateQuality)
			}
		}

		for _, n := range names {
			if n == "" {
				continue
			}

			used[n] = true
			video[n] = video[n] || cfgp.IsType == config.MediaTypeMovie ||
				cfgp.IsType == config.MediaTypeSeries
		}
	}

	var out []configFinding

	for _, q := range config.GetSettingsQualityAll() {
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
				"cutoff_resolution "+q.CutoffResolution+" isn't in wanted_resolution: the cutoff is never reached.",
			)

		case len(q.WantedQuality) > 0 && !slices.ContainsFunc(q.WantedQuality, func(s string) bool { return strings.EqualFold(s, q.CutoffQuality) }):
			add(
				checkWarning,
				"cutoff_quality "+q.CutoffQuality+" isn't in wanted_quality: the cutoff is never reached.",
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
	kinds := map[string]map[string]bool{}

	for _, cfgp := range configCheckGroups() {
		kind := pathExtensionKinds[cfgp.IsType]
		if kind == "" {
			continue
		}

		for i := range cfgp.Data {
			if kinds[cfgp.Data[i].TemplatePath] == nil {
				kinds[cfgp.Data[i].TemplatePath] = map[string]bool{}
			}

			kinds[cfgp.Data[i].TemplatePath][kind] = true
		}

		for i := range cfgp.DataImport {
			if kinds[cfgp.DataImport[i].TemplatePath] == nil {
				kinds[cfgp.DataImport[i].TemplatePath] = map[string]bool{}
			}

			kinds[cfgp.DataImport[i].TemplatePath][kind] = true
		}
	}

	var out []configFinding

	for _, p := range config.GetSettingsPathAll() {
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
					key+" "+strconv.Quote(
						v,
					)+" isn't 3 or 4 octal digits (like 0664): it is ignored.",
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

			if len(main) == 0 {
				msg := "allowed_" + kind + "_extensions is empty: every file in the folder (also .nfo, .jpg, .txt) is taken as " + kind + " and none is renamed."
				if len(norename) > 0 {
					msg += " allowed_" + kind + "_extensions_no_rename only counts with it."
				}

				add(checkWarning, msg)
			}
		}
	}

	return out
}

// checkConversionSettings reports conversion templates (convert_video,
// convert_audio, convert_image) that don't exist and converted files the
// import path's extensions don't take.
func checkConversionSettings() []configFinding {
	var out []configFinding

	for _, cfgp := range configCheckGroups() {
		for i := range cfgp.DataImport {
			d := &cfgp.DataImport[i]
			add := func(level, msg string) {
				out = append(out, configFinding{
					Area:    "Media groups",
					Level:   level,
					Subject: cfgp.NamePrefix + " · " + d.TemplatePath,
					Message: msg,
					Fix:     configPage("media"),
				})
			}

			for _, s := range []struct{ key, value, kind string }{
				{"convert_video", d.ConvertVideo, convert.KindVideo},
				{"convert_audio", d.ConvertAudio, convert.KindAudio},
				{"convert_image", d.ConvertImage, convert.KindImage},
			} {
				if s.value != "" && convert.Get(s.value, s.kind) == nil {
					add(checkError, s.key+" "+strconv.Quote(s.value)+" is no template ("+strings.Join(convert.Names(s.kind), ", ")+"): nothing is converted.")
				}
			}

			p := d.CfgPath
			if p == nil || cfgp.IsType == config.MediaTypePicture {
				continue
			}

			if t := convert.Get(d.ConvertVideo, convert.KindVideo); t != nil && len(p.AllowedVideoExtensions) > 0 &&
				!slices.ContainsFunc(slices.Concat(p.AllowedVideoExtensions, p.AllowedVideoExtensionsNoRename), func(e string) bool { return sameExt(e, ".mkv") }) {
				add(checkWarning, "convert_video makes .mkv files, which allowed_video_extensions of path "+p.Name+" doesn't list: converted videos aren't organized.")
			}

			if t := convert.Get(d.ConvertAudio, convert.KindAudio); t != nil && len(p.AllowedAudioExtensions) > 0 &&
				!slices.ContainsFunc(slices.Concat(p.AllowedAudioExtensions, p.AllowedAudioExtensionsNoRename), func(e string) bool { return sameExt(e, t.Ext) }) {
				add(checkWarning, "convert_audio makes "+t.Ext+" files, which allowed_audio_extensions of path "+p.Name+" doesn't list: converted files aren't organized.")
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

	for _, t := range config.GetSettingsBackupAll() {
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
				Area: "Backups", Level: checkError, Subject: "rclone", Fix: configPage("general"),
				Message: cloudbackup.Executable() + " wasn't found: install rclone or set rclone_path; no file is copied.",
			})
		}
	}

	return out
}

// sameExt compares extensions with or without their dot.
func sameExt(a, b string) bool {
	return strings.EqualFold(strings.TrimPrefix(strings.TrimSpace(a), "."), strings.TrimPrefix(b, "."))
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
		Subject: "GPU encoding (player_hwaccel " + hw + ")",
		Fix:     configPage("general"),
	}

	if hw == "auto" {
		found, results := detectHWAccel(ctx)
		if found == "none" {
			var why []string

			for _, name := range hwEncoders {
				why = append(why, name+": "+results[name].Error())
			}

			f.Level, f.Message = checkWarning, "No GPU encoder works, the CPU converts ("+strings.Join(
				why,
				"; ",
			)+")."
		} else {
			f.Level, f.Message = checkOK, found+" works and is used."
		}

		return []configFinding{f}
	}

	if err := testHWEncoder(ctx, hw); err != nil {
		f.Level, f.Message = checkError, hw+" doesn't work here, the CPU converts instead: "+err.Error()
	} else {
		f.Level, f.Message = checkOK, hw+" works."
	}

	return []configFinding{f}
}

// checkSettingValues runs the checks of single settings; one that finds
// nothing says what it checked (an OK row), so the result shows that it ran.
func checkSettingValues() []configFinding {
	counts := settingCounts()

	var out []configFinding

	for _, c := range []struct {
		area, page string
		run        func() []configFinding
		ok         string
	}{
		{"Templates", "media", checkTemplates, fmt.Sprintf("%d naming and notification templates parse.", counts.templates)},
		{"Regex", "regex", checkRegexes, fmt.Sprintf("%d expressions of %d [[regex]] entries compile.", counts.regexes, len(config.GetSettingsRegexAll()))},
		{"Scheduler", "scheduler", checkSchedulers, fmt.Sprintf("%d intervals and cron entries of %d schedulers can be used.", counts.schedules, len(config.GetSettingsSchedulerAll()))},
		{"Services", "general", checkProviderKeys, "Every switched-on service has its key or server."},
		{"Indexers", "indexers", checkIndexerSettings, fmt.Sprintf("%d enabled indexers have their address, key and usable limits.", counts.indexers)},
		{"Download clients", "downloader", checkDownloaderSettings, fmt.Sprintf("%d enabled download clients have their connection settings.", counts.clients)},
		{"Notifications", "notifications", checkNotificationSettings, fmt.Sprintf("%d notifications have the fields their type needs.", len(config.GetSettingsNotificationAll()))},
		{"Qualities", "quality", checkQualitySettings, fmt.Sprintf("%d qualities used by media groups have indexers, wanted values, a cutoff and a ranking.", counts.qualities)},
		{"Backups", "backup", checkBackupSettings, "Enabled backup targets have media groups and rclone is there."},
		{"Conversion", "media", checkConversionSettings, "Conversion templates of the import paths exist and their files are taken."},
		{"Paths", "paths", checkPathSettings, fmt.Sprintf("%d paths: extensions, presort and move folders, permissions.", len(config.GetSettingsPathAll()))},
	} {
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

	for _, cfgp := range configCheckGroups() {
		if cfgp.Naming != "" {
			n.templates++
		}

		for i := range cfgp.Notification {
			n.templates += map[bool]int{true: 1}[cfgp.Notification[i].Title != ""] + map[bool]int{true: 1}[cfgp.Notification[i].Message != ""]
		}
	}

	for _, r := range config.GetSettingsRegexAll() {
		n.regexes += len(r.Required) + len(r.Rejected)
	}

	for _, sc := range config.GetSettingsSchedulerAll() {
		v := reflect.ValueOf(sc)
		for i := range v.NumField() {
			name := v.Type().Field(i).Name
			if v.Field(i).Kind() == reflect.String && v.Field(i).String() != "" &&
				(strings.HasPrefix(name, "Interval") || strings.HasPrefix(name, "Cron")) {
				n.schedules++
			}
		}
	}

	for _, ind := range config.GetSettingsIndexerAll() {
		if ind.Enabled {
			n.indexers++
		}
	}

	for _, dl := range config.GetSettingsDownloaderAll() {
		if dl.Enabled {
			n.clients++
		}
	}

	used := map[string]bool{}

	for _, cfgp := range configCheckGroups() {
		if cfgp.IsType == config.MediaTypePicture || cfgp.IsType == config.MediaTypeGame {
			continue
		}

		used[cfgp.TemplateQuality] = cfgp.TemplateQuality != ""
		for i := range cfgp.Lists {
			if cfgp.Lists[i].Enabled && cfgp.Lists[i].TemplateQuality != "" {
				used[cfgp.Lists[i].TemplateQuality] = true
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
