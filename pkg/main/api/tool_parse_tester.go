package api

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// renderTestParsePage renders a page for testing string parsing.
func renderTestParsePage(csrfToken string) gomponents.Node {
	media := config.GetSettingsMediaAll()

	lists := make(
		[]string,
		0,
		len(media.Movies)+len(media.Series)+len(media.Music)+len(media.Books)+len(media.AudioBooks)+
			len(media.Comics)+len(media.Games),
	)
	for movyIndex := range media.Movies {
		lists = append(lists, media.Movies[movyIndex].NamePrefix)
	}

	for seriesIndex := range media.Series {
		lists = append(lists, media.Series[seriesIndex].NamePrefix)
	}

	for musicIndex := range media.Music {
		lists = append(lists, media.Music[musicIndex].NamePrefix)
	}

	for bookIndex := range media.Books {
		lists = append(lists, media.Books[bookIndex].NamePrefix)
	}

	for audioBookIndex := range media.AudioBooks {
		lists = append(lists, media.AudioBooks[audioBookIndex].NamePrefix)
	}

	for comicIndex := range media.Comics {
		lists = append(lists, media.Comics[comicIndex].NamePrefix)
	}

	// Games: the name as the game scan reads it, and the wanted games a
	// release of this name would be downloaded for.
	for gameIndex := range media.Games {
		lists = append(lists, media.Games[gameIndex].NamePrefix)
	}

	qualitycfg := config.GetSettingsQualityAll()

	qualities := make([]string, 0, len(qualitycfg))
	for qualitycfgIndex := range qualitycfg {
		qualities = append(qualities, qualitycfg[qualitycfgIndex].Name)
	}

	return html.Div(
		html.Class("config-section-enhanced"),

		// Enhanced page header with gradient background
		renderEnhancedPageHeader(
			"fa-solid fa-flask",
			"String Parse Test",
			"Test the file parser with different filename patterns. This tool helps you understand how the parser extracts metadata from filenames.",
		),

		html.Form(
			html.Class("config-form"),
			html.ID("parseTestForm"),

			// A picked file is a full path: it is parsed as the import does.
			renderFormGroupAddon("testparse", map[string]string{
				"Filename": "Enter a filename to parse (e.g., 'The.Matrix.1999.1080p.BluRay.x264-RARBG'), or browse for a file in the configured paths (this ticks Use Path and Use Folder)",
			}, map[string]string{
				"Filename": "Filename",
			}, "Filename", "text", "", nil, fileBrowseAddon(
				"testparse_Filename", "testparse_UsePath", "testparse_UseFolder",
			)),

			renderFormGroup("testparse", map[string]string{
				"ConfigKey": "Select the media configuration to use for parsing",
			}, map[string]string{
				"ConfigKey": "Media Config",
			}, "ConfigKey", "select", "", map[string][]string{
				"options": lists,
			}),

			renderFormGroup("testparse", map[string]string{
				"QualityKey": "Select the quality configuration to use",
			}, map[string]string{
				"QualityKey": "Quality Config",
			}, "QualityKey", "select", "", map[string][]string{
				"options": qualities,
			}),

			mediaConfigQualityScript("testparse_ConfigKey", "testparse_QualityKey"),

			renderFormGroup("testparse", map[string]string{
				"UsePath": "Parse as full path instead of just filename",
			}, map[string]string{
				"UsePath": "Use Path",
			}, "UsePath", "checkbox", false, nil),

			renderFormGroup("testparse", map[string]string{
				"UseFolder": "Use folder information in parsing",
			}, map[string]string{
				"UseFolder": "Use Folder",
			}, "UseFolder", "checkbox", false, nil),

			renderHTMXSubmitButton(
				"Parse",
				"parseResults",
				"/admin/testparse",
				"parseTestForm",
				csrfToken,
			),
			html.Div(
				html.Class("form-group submit-group"),
				createButton(
					"Reset",
					"button",
					"btn btn-secondary ml-2",
					gomponents.Attr(
						"onclick",
						"document.getElementById('parseTestForm').reset(); document.getElementById('testparse_ConfigKey').dispatchEvent(new Event('change')); document.getElementById('parseResults').innerHTML = '';",
					),
				),
			),
		),

		html.Div(
			html.ID("parseResults"),
			html.Class("mt-4"),
			html.Style("min-height: 50px;"),
		),
	)
}

// renderParseResults renders the parsing results in a formatted table.
func renderParseResults(
	m *database.ParseInfo,
	originalFilename, configKey, qualityKey string,
) string {
	resultRows := []gomponents.Node{
		// Header information
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Original Filename:"))),
			html.Td(gomponents.Text(originalFilename)),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Config Used:"))),
			html.Td(gomponents.Text(configKey)),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Quality Used:"))),
			html.Td(gomponents.Text(qualityKey)),
		),
		html.Tr(html.Td(gomponents.Attr("colspan", "2"), html.Hr())),

		// Basic media information
		html.Tr(html.Td(html.Strong(gomponents.Text("Title:"))), html.Td(gomponents.Text(m.Title))),
		html.Tr(html.Td(html.Strong(gomponents.Text("File:"))), html.Td(gomponents.Text(m.File))),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Year:"))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(m.Year), 10))),
		),
		html.Tr(html.Td(html.Strong(gomponents.Text("Date:"))), html.Td(gomponents.Text(m.Date))),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Identifier:"))),
			html.Td(gomponents.Text(m.Identifier)),
		),

		// Episode/Season information
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Season:"))),
			html.Td(gomponents.Text(strconv.Itoa(m.Season))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Season String:"))),
			html.Td(gomponents.Text(m.SeasonStr)),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Episode:"))),
			html.Td(gomponents.Text(strconv.Itoa(m.Episode))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Episode String:"))),
			html.Td(gomponents.Text(m.EpisodeStr)),
		),

		// Quality and technical information
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Quality:"))),
			html.Td(gomponents.Text(m.Quality)),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Resolution:"))),
			html.Td(gomponents.Text(m.Resolution)),
		),
		html.Tr(html.Td(html.Strong(gomponents.Text("Codec:"))), html.Td(gomponents.Text(m.Codec))),
		html.Tr(html.Td(html.Strong(gomponents.Text("Audio:"))), html.Td(gomponents.Text(m.Audio))),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Width x Height:"))),
			html.Td(gomponents.Text(fmt.Sprintf("%d x %d", m.Width, m.Height))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Runtime:"))),
			html.Td(gomponents.Text(fmt.Sprintf("%d min", m.Runtime))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Languages:"))),
			html.Td(gomponents.Text(logger.JoinStringsSep(m.Languages, ", "))),
		),

		// Flags and properties
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Extended:"))),
			html.Td(gomponents.Text(strconv.FormatBool(m.Extended))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Proper:"))),
			html.Td(gomponents.Text(strconv.FormatBool(m.Proper))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Repack:"))),
			html.Td(gomponents.Text(strconv.FormatBool(m.Repack))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Priority:"))),
			html.Td(gomponents.Text(strconv.Itoa(m.Priority))),
		),

		// External IDs
		html.Tr(
			html.Td(html.Strong(gomponents.Text("IMDB ID:"))),
			html.Td(gomponents.Text(m.Imdb)),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("TVDB ID:"))),
			html.Td(gomponents.Text(m.Tvdb)),
		),

		// Internal information
		html.Tr(html.Td(gomponents.Attr("colspan", "2"), html.Hr())),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("List ID:"))),
			html.Td(gomponents.Text(strconv.Itoa(m.ListID))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("First IDX:"))),
			html.Td(gomponents.Text(strconv.Itoa(m.FirstIDX))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("First Year IDX:"))),
			html.Td(gomponents.Text(strconv.Itoa(m.FirstYearIDX))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Temp ID:"))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(m.TempID), 10))),
		),

		// Database IDs
		html.Tr(html.Td(gomponents.Attr("colspan", "2"), html.Hr())),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Quality ID:"))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(m.QualityID), 10))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Resolution ID:"))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(m.ResolutionID), 10))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Codec ID:"))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(m.CodecID), 10))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Audio ID:"))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(m.AudioID), 10))),
		),

		// Movie IDs
		html.Tr(
			html.Td(html.Strong(gomponents.Text("DB Movie ID:"))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(m.DbmovieID), 10))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Movie ID:"))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(m.MovieID), 10))),
		),

		// Series IDs
		html.Tr(
			html.Td(html.Strong(gomponents.Text("DB Serie ID:"))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(m.DbserieID), 10))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("DB Serie Episode ID:"))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(m.DbserieEpisodeID), 10))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Serie ID:"))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(m.SerieID), 10))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text("Serie Episode ID:"))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(m.SerieEpisodeID), 10))),
		),
		parseIDRow("DB Book ID:", m.DbbookID, m.BookID, "Book ID:"),
		parseIDRow("DB Comic ID:", m.DbcomicID, m.ComicID, "Comic ID:"),
		parseIDRow("DB Audiobook ID:", m.DbaudiobookID, m.AudiobookID, "Audiobook ID:"),
		parseIDRow("DB Album ID:", m.DbalbumID, m.AlbumID, "Album ID:"),
		parseTextRow("Artist:", m.Artist),
		parseTextRow("ISBN:", m.ISBN),
		parseTextRow("ASIN:", m.ASIN),
		parseTextRow("MusicBrainz ID:", m.MusicBrainzID),
		parseTextRow("Audio format:", m.AudioFormat),

		// Internal strings (if not empty)
		func() gomponents.Node {
			if m.Str != "" {
				return html.Tr(
					html.Td(html.Strong(gomponents.Text("Internal String:"))),
					html.Td(gomponents.Text(m.Str)),
				)
			}

			return gomponents.Text("")
		}(),
		func() gomponents.Node {
			if m.RuntimeStr != "" {
				return html.Tr(
					html.Td(html.Strong(gomponents.Text("Runtime String:"))),
					html.Td(gomponents.Text(m.RuntimeStr)),
				)
			}

			return gomponents.Text("")
		}(),
		func() gomponents.Node {
			if m.TempTitle != "" {
				return html.Tr(
					html.Td(html.Strong(gomponents.Text("Temp Title:"))),
					html.Td(gomponents.Text(m.TempTitle)),
				)
			}

			return gomponents.Text("")
		}(),
	}

	results := html.Div(
		html.Class("card border-0 shadow-sm border-success mb-4"),
		html.Div(
			html.Class("card-header border-0 bg-success-subtle"),
			html.Div(
				html.Class("d-flex align-items-center justify-content-between"),
				html.Div(
					html.Class("d-flex align-items-center"),
					html.Span(
						html.Class("badge bg-success me-3"),
						html.I(html.Class("fas fa-code me-1")),
						gomponents.Text("Parse"),
					),
					html.H5(
						html.Class("card-title mb-0 text-success fw-bold"),
						gomponents.Text("Parse Results"),
					),
				),
				html.Span(
					html.Class("badge bg-success"),
					gomponents.Text(strconv.Itoa(len(resultRows))),
				),
			),
		),
		html.Div(
			html.Class("card-body p-0"),
			func() gomponents.Node {
				if len(resultRows) == 0 {
					return html.Div(
						html.Class("text-center p-5"),
						html.I(
							html.Class("fas fa-code mb-3"),
							html.Style("font-size: 3rem; color: #28a745; opacity: 0.3;"),
						),
						html.H5(html.Class("text-muted mb-2"), gomponents.Text("No Parse Results")),
						html.P(
							html.Class("text-muted small mb-0"),
							gomponents.Text("No parsing operations have been performed yet."),
						),
					)
				}

				return html.Table(
					html.Class("table table-hover mb-0"),
					html.Style("background: transparent;"),
					html.TBody(gomponents.Group(resultRows)),
				)
			}(),
		),
	)

	return renderComponentToString(results)
}

// parseIDRow shows a media type's database and list entry ids, when found.
func parseIDRow(dbLabel string, dbID, id uint, label string) gomponents.Node {
	if dbID == 0 && id == 0 {
		return nil
	}

	return gomponents.Group([]gomponents.Node{
		html.Tr(
			html.Td(html.Strong(gomponents.Text(dbLabel))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(dbID), 10))),
		),
		html.Tr(
			html.Td(html.Strong(gomponents.Text(label))),
			html.Td(gomponents.Text(strconv.FormatUint(uint64(id), 10))),
		),
	})
}

// parseTextRow shows a parsed value when there is one.
func parseTextRow(label, value string) gomponents.Node {
	if value == "" {
		return nil
	}

	return html.Tr(html.Td(html.Strong(gomponents.Text(label))), html.Td(gomponents.Text(value)))
}

// renderGameParseResults shows how the game scan reads a file name, the
// games of the group with that title, and the group's wanted games a
// release of this name would be downloaded for (with its score).
func renderGameParseResults(
	filename string,
	cfgp *config.MediaTypeConfig,
	configKey, qualityKey string,
) string {
	n := games.ParseName(filename)

	rows := []gomponents.Node{
		parseTextRow("Original Filename:", filename),
		parseTextRow("Config Used:", configKey),
		parseTextRow("Quality Used:", qualityKey),
		html.Tr(html.Td(gomponents.Attr("colspan", "2"), html.Hr())),
		parseTextRow("Title:", n.Title),
		parseTextRow("Region:", n.Region),
		parseTextRow("Flags:", logger.JoinStringsSep(n.Flags, ", ")),
	}
	if n.Year > 0 {
		rows = append(rows, parseTextRow("Year:", strconv.Itoa(n.Year)))
	}

	have := database.StructscanT[database.Game](
		false,
		10,
		"select "+database.GameColumns+" from games where media_group = ? and lower(title) = lower(?) order by system, location limit 10",
		&cfgp.Name,
		&n.Title,
	)

	rows = append(rows, html.Tr(html.Td(gomponents.Attr("colspan", "2"), html.Hr())))
	if len(have) == 0 {
		rows = append(rows, parseTextRow("In the collection:", "no game of this title"))
	}

	for haveIndex := range have {
		rows = append(rows, parseTextRow(
			"In the collection:",
			logger.JoinStrings(
				have[haveIndex].Title,
				" (",
				games.SystemByID(have[haveIndex].System).Title,
				") - ",
				have[haveIndex].Location,
			),
		))
	}

	type fit struct {
		w     database.GameWanted
		score int
	}

	var fits []fit

	wanted := database.GameWantedList(&cfgp.Name)
	for wantedIndex := range wanted {
		if s := games.ReleaseScore(
			&wanted[wantedIndex],
			&apiexternal_v2.Nzb{Title: filename},
		); s >= 0 {
			fits = append(fits, fit{wanted[wantedIndex], s})
		}
	}

	slices.SortFunc(fits, func(a, b fit) int { return b.score - a.score })

	if len(fits) == 0 {
		rows = append(
			rows,
			parseTextRow(
				"Fits wanted game:",
				"none (the title words and the system must be in the name)",
			),
		)
	}

	for fitIndex := range fits {
		f := fits[fitIndex]

		rows = append(rows, parseTextRow(
			"Fits wanted game:",
			fmt.Sprintf(
				"%s (%s, %s) - score %d",
				f.w.Title,
				games.SystemByID(f.w.System).Title,
				f.w.Status,
				f.score,
			),
		))
	}

	return renderComponentToString(html.Div(
		html.Class("card border-0 shadow-sm"),
		html.Div(html.Class("card-body"),
			html.H5(html.Class("card-title"), gomponents.Text("Game name")),
			html.Table(html.Class("table table-sm"), html.TBody(rows...)),
		),
	))
}
