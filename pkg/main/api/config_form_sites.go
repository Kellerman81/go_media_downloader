package api

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The [[sites]] section: external sites searched and downloaded from with
// yt-dlp (sites package, External Sites page).

// siteGroupOptions are the media groups of a site media type.
func siteGroupOptions(mediaType string) []SelectOption {
	names := siteGroupTypes()[mediaType]
	out := make([]SelectOption, 0, len(names)+1)

	out = append(out, SelectOption{Value: "", Label: "— choose a group —"})

	for i := range names {
		out = append(out, SelectOption{Value: names[i], Label: names[i]})
	}

	return out
}

// siteChoice is a labelled value of a site select.
type siteChoice struct{ value, label string }

func siteChoices(choices ...siteChoice) []SelectOption {
	out := make([]SelectOption, 0, len(choices))
	for i := range choices {
		out = append(out, SelectOption{Value: choices[i].value, Label: choices[i].label})
	}

	return out
}

var (
	siteResolutionChoices = siteChoices(
		siteChoice{
			"0",
			"Best available",
		},
		siteChoice{"2160", "2160p (4K)"},
		siteChoice{"1440", "1440p"},
		siteChoice{
			"1080",
			"1080p (Full HD)",
		},
		siteChoice{"720", "720p"},
		siteChoice{"480", "480p"},
		siteChoice{"360", "360p"},
	)
	siteVideoCodecChoices = siteChoices(
		siteChoice{"", "Best available"},
		siteChoice{"h264", "H.264 (plays everywhere)"},
		siteChoice{
			"h265",
			"H.265 / HEVC (smaller)",
		},
		siteChoice{"vp9", "VP9"},
		siteChoice{"av1", "AV1 (smallest, newer devices)"},
	)
	siteAudioCodecChoices = siteChoices(
		siteChoice{
			"",
			"Best available",
		},
		siteChoice{"aac", "AAC (plays everywhere)"},
		siteChoice{"opus", "Opus"},
	)
	siteContainerChoices = siteChoices(siteChoice{"", "MKV (default)"}, siteChoice{"mp4", "MP4"})
	siteTrackChoices     = siteChoices(
		siteChoice{
			"",
			"Main track",
		},
		siteChoice{"language", "First of Audio Languages"},
		siteChoice{"languages", "Every listed language"},
	)
	siteSubtitleChoices = siteChoices(
		siteChoice{
			"",
			"All",
		},
		siteChoice{"languages", "Only Subtitle Languages"},
		siteChoice{"none", "None"},
	)
	siteAudioFormatChoices = siteChoices(
		siteChoice{"", "M4A / AAC (default)"},
		siteChoice{"mp3", "MP3"},
		siteChoice{"opus", "Opus"},
		siteChoice{
			"flac",
			"FLAC",
		},
		siteChoice{"alac", "ALAC"},
		siteChoice{"wav", "WAV"},
		siteChoice{"aac", "AAC"},
		siteChoice{"vorbis", "Vorbis (OGG)"},
		siteChoice{"best", "As the site sends it"},
	)
	siteAudioQualityChoices = siteChoices(
		siteChoice{"", "Default"},
		siteChoice{"best", "Best"},
		siteChoice{"320K", "320 kbit/s"},
		siteChoice{
			"256K",
			"256 kbit/s",
		},
		siteChoice{"192K", "192 kbit/s"},
		siteChoice{"128K", "128 kbit/s"},
	)
	siteMediaTypeChoices = siteChoices(
		siteChoice{"movie", "Movie (video)"}, siteChoice{"series", "Series (video)"},
		siteChoice{"music", "Music (audio)"}, siteChoice{"audiobook", "Audiobook (audio)"},
	)
	siteMetadataChoices = siteChoices(
		siteChoice{"", "None: search the site"}, siteChoice{"itunes", "iTunes"},
		siteChoice{"deezer", "Deezer"}, siteChoice{"spotify", "Spotify"},
	)
)

// siteLanguageChoices are the ISO 639-1 languages of the language lists.
func siteLanguageChoices() []SelectOption {
	options := make([]SelectOption, 0, len(config.LanguageNames))
	for code, name := range config.LanguageNames {
		options = append(
			options,
			SelectOption{Value: code, Label: logger.JoinStrings(name, " (", code, ")")},
		)
	}

	return options
}

// siteSection is a group of the site form shown only for video or audio
// downloads (siteFormScript).
func siteSection(kind string, node gomponents.Node) gomponents.Node {
	return html.Div(html.Data("site-kind", kind), node)
}

func renderSiteForm(idx int, configv *config.SiteConfig) gomponents.Node {
	comments := logger.GetFieldComments(configv)
	displayNames := logger.GetFieldDisplayNames(configv)
	group := logger.JoinStrings("sites_", strconv.Itoa(idx))
	accordionID := logger.JoinStrings("sitesConfigAccordion-", strconv.Itoa(idx))
	id := func(name string) string { return logger.JoinStrings(name, "-sites-", strconv.Itoa(idx)) }
	mediaType := cmp.Or(configv.MediaType, "movie")

	return renderOptimizedArrayItemForm("sites", configv.Name, "Site", configv, html.Div(
		html.Class("accordion"),
		html.ID(accordionID),
		html.Data("site-form", ""),
		renderConfigGroupWithParent("Site", id("basic"), true,
			[]FormFieldDefinition{
				{Name: "", Type: "removebutton"},
				{Name: "Name", Type: "text", Value: configv.Name},
				{
					Name:    "MediaType",
					Type:    "choice",
					Value:   mediaType,
					Options: siteMediaTypeChoices,
				},
				{
					Name:    "MediaGroup",
					Type:    "choice",
					Value:   configv.MediaGroup,
					Options: siteGroupOptions(mediaType),
				},
				{Name: "SearchURL", Type: "text", Value: configv.SearchURL},
				{
					Name:    "Metadata",
					Type:    "choice",
					Value:   configv.Metadata,
					Options: siteMetadataChoices,
				},
				{Name: "AudioSearch", Type: "text", Value: configv.AudioSearch},
			}, group, comments, displayNames, accordionID),
		siteSection("video", renderConfigGroupWithParent("Video", id("video"), false,
			[]FormFieldDefinition{
				{
					Name:    "MaxResolution",
					Type:    "choice",
					Value:   configv.MaxResolution,
					Options: siteResolutionChoices,
				},
				{
					Name:    "VideoCodec",
					Type:    "choice",
					Value:   configv.VideoCodec,
					Options: siteVideoCodecChoices,
				},
				{
					Name:    "AudioCodec",
					Type:    "choice",
					Value:   configv.AudioCodec,
					Options: siteAudioCodecChoices,
				},
				{
					Name:    "Container",
					Type:    "choice",
					Value:   configv.Container,
					Options: siteContainerChoices,
				},
				{
					Name:    "AudioTracks",
					Type:    "choice",
					Value:   configv.AudioTracks,
					Options: siteTrackChoices,
				},
				{
					Name:    "AudioLanguages",
					Type:    "arrayselectarray",
					Value:   configv.AudioLanguages,
					Options: siteLanguageChoices(),
				},
			}, group, comments, displayNames, accordionID)),
		siteSection("video", renderConfigGroupWithParent("Subtitles", id("subtitles"), false,
			[]FormFieldDefinition{
				{
					Name:    "Subtitles",
					Type:    "choice",
					Value:   configv.Subtitles,
					Options: siteSubtitleChoices,
				},
				{
					Name:    "SubtitleLanguages",
					Type:    "arrayselectarray",
					Value:   configv.SubtitleLanguages,
					Options: siteLanguageChoices(),
				},
				{Name: "AutoSubtitles", Type: "checkbox", Value: configv.AutoSubtitles},
			}, group, comments, displayNames, accordionID)),
		siteSection("audio", renderConfigGroupWithParent("Audio", id("audio"), false,
			[]FormFieldDefinition{
				{
					Name:    "AudioFormat",
					Type:    "choice",
					Value:   configv.AudioFormat,
					Options: siteAudioFormatChoices,
				},
				{
					Name:    "AudioQuality",
					Type:    "choice",
					Value:   configv.AudioQuality,
					Options: siteAudioQualityChoices,
				},
			}, group, comments, displayNames, accordionID)),
		renderConfigGroupWithParent("Login", id("login"), false,
			[]FormFieldDefinition{
				{Name: "CookiesFile", Type: "text", Value: configv.CookiesFile},
				{Name: "Username", Type: "text", Value: configv.Username},
				{Name: "Password", Type: "password", Value: configv.Password},
			}, group, comments, displayNames, accordionID),
		renderConfigGroupWithParent("Advanced", id("advanced"), false,
			[]FormFieldDefinition{
				{Name: "Format", Type: "text", Value: configv.Format},
				{Name: "Args", Type: "array", Value: configv.Args},
			}, group, comments, displayNames, accordionID),
	))
}

// siteGroupTypes are the media groups of each site media type, for the
// script that offers only those of the chosen type.
func siteGroupTypes() map[string][]string {
	media := config.GetSettingsMediaAll()
	out := make(map[string][]string, len(config.SiteMediaTypes))

	if media == nil {
		return out
	}

	for i := range config.SiteMediaTypes {
		groups := config.SiteGroups(media, config.SiteMediaTypes[i])
		names := make([]string, 0, len(groups))

		for g := range groups {
			names = append(names, groups[g].Name)
		}

		slices.Sort(names)

		out[config.SiteMediaTypes[i]] = names
	}

	return out
}

// siteFormScript offers the media groups of the chosen media type and
// shows the Video and Subtitles or the Audio sections.
func siteFormScript() gomponents.Node {
	groups, _ := json.Marshal(siteGroupTypes())

	return html.Script(gomponents.Raw(logger.JoinStrings(`(function () {
var groups = `, string(groups), `;
function apply(form, keep) {
	var type = form.querySelector('select[name$="_MediaType"]');
	var group = form.querySelector('select[name$="_MediaGroup"]');
	if (!type || !group) return;
	var audio = type.value === 'music' || type.value === 'audiobook';
	form.querySelectorAll('[data-site-kind]').forEach(function (s) {
		s.hidden = s.getAttribute('data-site-kind') !== (audio ? 'audio' : 'video');
	});
	if (keep) return;
	var current = group.value;
	var names = groups[type.value] || [];
	group.innerHTML = '';
	var empty = document.createElement('option');
	empty.value = ''; empty.textContent = names.length ? '— choose a group —' : '— no ' + type.value + ' group —';
	group.appendChild(empty);
	names.forEach(function (n) {
		var o = document.createElement('option');
		o.value = n; o.textContent = n;
		if (n === current) o.selected = true;
		group.appendChild(o);
	});
}
document.addEventListener('change', function (e) {
	if (e.target.matches('[data-site-form] select[name$="_MediaType"]')) apply(e.target.closest('[data-site-form]'), false);
});
function all() { document.querySelectorAll('[data-site-form]').forEach(function (f) { apply(f, true); }); }
document.addEventListener('DOMContentLoaded', all);
document.addEventListener('htmx:afterSwap', all);
all();
})();`)))
}

func renderSitesConfig(configv []config.SiteConfig, csrfToken string) gomponents.Node {
	return html.Div(
		renderGenericConfigSection(configv, csrfToken, RenderConfigOptions{
			Title: "External Sites",
			Subtitle: "Sites to search and download from with yt-dlp: a search URL with {query} (YouTube, SoundCloud, Dailymotion, ...) or a music catalog " +
				"(iTunes, Deezer, Spotify) whose tracks are then searched on YouTube. Downloads go to the import folder of the chosen media group. " +
				"No DRM protected streams.",
			Icon:           "globe",
			FormContainer:  "sitesContainer",
			AddButtonText:  "Add Site",
			AddEndpoint:    "/admin/manage/sites/form",
			SubmitEndpoint: "/admin/config/sites/update",
		}, func(i int, cfg config.SiteConfig, _ string) gomponents.Node {
			return renderSiteForm(i, &cfg)
		}),
		renderSiteSearchHelp(),
		siteFormScript(),
		html.P(
			html.Class("mt-3"),
			html.A(
				html.Href("/admin/sites"),
				gomponents.Text("External Sites page: search and download"),
			),
		),
	)
}

// siteSearchPrefixes are yt-dlp's search prefixes (its extractors with a
// search key; yt-dlp --list-extractors shows the current ones).
var siteSearchPrefixes = [][3]string{
	{"ytsearch", "YouTube", "ytsearch20:{query}"},
	{"scsearch", "SoundCloud", "scsearch20:{query}"},
	{"gvsearch", "Google Video (videos of many sites)", "gvsearch20:{query}"},
	{"yvsearch", "Yahoo Video", "yvsearch20:{query}"},
	{"bilisearch", "Bilibili", "bilisearch20:{query}"},
	{"nicosearch", "Niconico (nicosearchdate: newest first)", "nicosearch20:{query}"},
	{"rkfnsearch", "Rokfin", "rkfnsearch20:{query}"},
	{"prxstories", "PRX stories (public radio; prxseries: series)", "prxstories20:{query}"},
}

// siteSearchURLs are search pages yt-dlp reads as a list.
var siteSearchURLs = [][2]string{
	{
		"YouTube (with YouTube's filters in the URL)",
		"https://www.youtube.com/results?search_query={query}",
	},
	{"YouTube Music", "https://music.youtube.com/search?q={query}"},
	{"Dailymotion", "https://www.dailymotion.com/search/{query}/videos"},
	{"Niconico", "https://www.nicovideo.jp/search/{query}"},
}

// renderSiteSearchHelp explains the Search URL: the prefixes and search
// pages yt-dlp knows.
func renderSiteSearchHelp() gomponents.Node {
	code := func(s string) gomponents.Node { return html.Code(gomponents.Text(s)) }

	prefixRows := make([]gomponents.Node, 0, len(siteSearchPrefixes))
	for i := range siteSearchPrefixes {
		p := &siteSearchPrefixes[i]

		prefixRows = append(prefixRows, html.Tr(
			html.Td(code(p[0])), html.Td(gomponents.Text(p[1])), html.Td(code(p[2])),
		))
	}

	urlRows := make([]gomponents.Node, 0, len(siteSearchURLs))
	for i := range siteSearchURLs {
		u := &siteSearchURLs[i]

		urlRows = append(urlRows, html.Tr(html.Td(gomponents.Text(u[0])), html.Td(code(u[1]))))
	}

	table := func(head []string, rows []gomponents.Node) gomponents.Node {
		cells := make([]gomponents.Node, 0, len(head))
		for i := range head {
			cells = append(cells, html.Th(gomponents.Text(head[i])))
		}

		return html.Div(html.Class("table-responsive"), html.Table(
			html.Class("table table-sm align-middle mb-3"),
			html.THead(html.Tr(cells...)),
			html.TBody(rows...),
		))
	}

	return html.Div(
		html.Class("card mt-3"),
		html.Div(
			html.Class("card-header"),
			html.I(html.Class("fa-solid fa-circle-info me-2")),
			gomponents.Text("Search URL: what to enter"),
		),
		html.Div(
			html.Class("card-body"),
			html.P(
				gomponents.Text(
					"The Search URL is what yt-dlp gets for a search; ",
				),
				code("{query}"),
				gomponents.Text(
					" becomes the search text. It is either a search prefix or the address of a search page.",
				),
			),
			html.H6(gomponents.Text("Search prefixes")),
			html.P(
				html.Class("small"),
				gomponents.Text(
					"A prefix names the site, the number after it how many results: ",
				),
				code("ytsearch20:{query}"),
				gomponents.Text(
					" means: search YouTube for the text and list the first 20 results. Without a number (",
				),
				code("ytsearch:{query}"),
				gomponents.Text(") only the first result comes back; "),
				code("all"),
				gomponents.Text(" ("),
				code("ytsearchall:{query}"),
				gomponents.Text(
					") lists everything the site gives, which is slow. The search page shows at most 25 results; more make the search slower.",
				),
			),
			table([]string{"Prefix", "Searches", "Example"}, prefixRows),
			html.H6(gomponents.Text("Search pages")),
			html.P(
				html.Class("small"),
				gomponents.Text("A search page's address with "),
				code("{query}"),
				gomponents.Text(
					" where the search text goes (it is URL-encoded). It only works for sites whose search pages yt-dlp can read:",
				),
			),
			table([]string{"Site", "Search URL"}, urlRows),
			html.P(
				html.Class("small text-muted mb-0"),
				gomponents.Text("Other sites: "),
				code("yt-dlp --list-extractors"),
				gomponents.Text(
					" lists what the installed yt-dlp knows (names ending in \":search\" or \":search_url\"); a site without one can't be searched, "+
						"but its videos can still be downloaded by URL. Music by artist and album: set Metadata Catalog (iTunes, Deezer, Spotify) instead, "+
						"the audio is then found with Audio Search (default ",
				),
				code("ytsearch1:{artist} - {title} audio"),
				gomponents.Text(", the first YouTube result)."),
			),
		),
	)
}

// createSiteConfig reads a site from the form.
func createSiteConfig(index string, c *gin.Context) (config.SiteConfig, error) {
	var cfg config.SiteConfig

	builder := NewConfigBuilder(c, "sites_"+index, "")

	builder.
		SetStringRequired(&cfg.Name, "Name").
		SetString(&cfg.SearchURL, "SearchURL").
		SetString(&cfg.Metadata, "Metadata").
		SetString(&cfg.AudioSearch, "AudioSearch").
		SetString(&cfg.MediaType, "MediaType").
		SetString(&cfg.MediaGroup, "MediaGroup").
		SetInt(&cfg.MaxResolution, "MaxResolution").
		SetString(&cfg.VideoCodec, "VideoCodec").
		SetString(&cfg.AudioCodec, "AudioCodec").
		SetString(&cfg.Container, "Container").
		SetString(&cfg.AudioTracks, "AudioTracks").
		SetStringArrayFromForm(&cfg.AudioLanguages, "AudioLanguages").
		SetString(&cfg.Subtitles, "Subtitles").
		SetStringArrayFromForm(&cfg.SubtitleLanguages, "SubtitleLanguages").
		SetBool(&cfg.AutoSubtitles, "AutoSubtitles").
		SetString(&cfg.AudioFormat, "AudioFormat").
		SetString(&cfg.AudioQuality, "AudioQuality").
		SetString(&cfg.CookiesFile, "CookiesFile").
		SetString(&cfg.Username, "Username").
		SetString(&cfg.Password, "Password").
		SetString(&cfg.Format, "Format").
		SetStringArrayFromForm(&cfg.Args, "Args")

	return cfg, builder.Err()
}

// HandleSitesConfigUpdate saves the [[sites]] section.
func HandleSitesConfigUpdate(c *gin.Context) {
	configs, err := parseConfigFromForm(c, "sites", createSiteConfig)
	if err != nil {
		c.String(
			200,
			renderAlert(logger.JoinStrings("Failed to parse the sites: ", err.Error()), "danger"),
		)

		return
	}

	if err := saveConfig(configs); err != nil {
		c.String(
			200,
			renderAlert(logger.JoinStrings("Failed to save the sites: ", err.Error()), "danger"),
		)

		return
	}

	c.String(200, renderAlert("Sites updated successfully!", "success"))
}
