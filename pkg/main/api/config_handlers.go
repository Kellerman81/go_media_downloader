package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scheduler"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// handleConfigUpdate provides a generic pattern for handling config updates.
func handleConfigUpdate[T any](
	c *gin.Context,
	configType string,
	parseFunc func(*gin.Context) ([]T, error),
	saveFunc func([]T) error,
) {
	if err := c.Request.ParseForm(); err != nil {
		c.String(
			http.StatusOK,
			renderAlert(logger.JoinStrings("Failed to parse form data ", err.Error()), "danger"),
		)

		return
	}

	configs, err := parseFunc(c)
	if err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Configuration validation failed: ", err.Error()),
				"danger",
			),
		)

		return
	}

	if err := saveFunc(configs); err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to save ", configType, " configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	c.String(
		http.StatusOK,
		renderAlert(
			logger.JoinStrings(strings.ToTitle(configType), " configuration updated successfully!"),
			"success",
		),
	)
}

// HandleGeneralConfigUpdate is a gin handler that processes the general config form submission.
func HandleGeneralConfigUpdate(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		c.String(http.StatusOK, renderAlert("Failed to parse form data", "danger"))

		return
	}

	updatedConfig, err := parseGeneralConfig(c)
	if err != nil {
		c.String(
			http.StatusOK,
			renderAlert("Failed to update "+err.Error(), "danger"),
		)

		return
	}

	// Validate the configuration
	if err := validateGeneralConfig(&updatedConfig); err != nil {
		c.String(
			http.StatusOK,
			renderAlert("Failed to update "+err.Error(), "danger"),
		)

		return
	}

	oldCountry := strings.ToUpper(
		strings.TrimSpace(config.GetSettingsGeneral().CertificationCountry),
	)

	// Save the configuration
	if err := saveConfig(&updatedConfig); err != nil {
		c.String(
			http.StatusOK,
			renderAlert("Failed to update "+err.Error(), "danger"),
		)

		return
	}

	// Another country's ratings: every title is asked again.
	if strings.ToUpper(strings.TrimSpace(updatedConfig.CertificationCountry)) != oldCountry {
		database.ResetAgeRatings()
	}

	// UseCronInsteadOfInterval is part of every schedule.
	scheduler.Reload()

	// Notification providers carry the general user agent.
	providers.RegisterNotificationProviders()
	providers.ReloadGeneralProviders()

	c.String(http.StatusOK, renderAlert("Update successful", "success"))
}

// HandleImdbConfigUpdate handles IMDB configuration updates.
func HandleImdbConfigUpdate(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		c.String(http.StatusOK, renderAlert("Failed to parse form data", "danger"))

		return
	}

	updatedConfig := config.GetToml().Imdbindexer

	builder := &ConfigBuilder{context: c, prefix: "imdb"}
	builder.SetStringMultiSelectArray(&updatedConfig.Indexedtypes, "Indexedtypes").
		SetStringArrayFromForm(&updatedConfig.Indexedlanguages, "Indexedlanguages").
		SetBool(&updatedConfig.Indexfull, "Indexfull").
		SetInt(&updatedConfig.ImdbIDSize, "ImdbIDSize").
		SetBool(&updatedConfig.UseMemory, "UseMemory")

	if err := builder.Err(); err != nil {
		c.String(
			http.StatusOK,
			renderAlert("Failed to update: "+err.Error(), "danger"),
		)

		return
	}

	// Validate the configuration
	if err := validateImdbConfig(&updatedConfig); err != nil {
		c.String(
			http.StatusOK,
			renderAlert("Failed to update: "+err.Error(), "danger"),
		)

		return
	}

	// Save the configuration
	if err := saveConfig(&updatedConfig); err != nil {
		c.String(
			http.StatusOK,
			renderAlert("Failed to update: "+err.Error(), "danger"),
		)

		return
	}

	c.String(http.StatusOK, renderAlert("IMDB configuration updated successfully", "success"))
}

// HandleMediaConfigUpdate handles media configuration updates.
func HandleMediaConfigUpdate(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		c.String(
			http.StatusOK,
			renderAlert(logger.JoinStrings("Failed to parse form data ", err.Error()), "danger"),
		)

		return
	}

	var (
		newConfig config.MediaConfig
		errs      [8]error
	)

	newConfig.Movies, errs[0] = parseMediaConfigs(c, "movies")
	newConfig.Series, errs[1] = parseMediaConfigs(c, "series")
	newConfig.Books, errs[2] = parseMediaConfigs(c, "books")
	newConfig.AudioBooks, errs[3] = parseMediaConfigs(c, "audiobooks")
	newConfig.Music, errs[4] = parseMediaConfigs(c, "music")
	newConfig.Pictures, errs[5] = parseMediaConfigs(c, "pictures")
	newConfig.Games, errs[6] = parseMediaConfigs(c, "games")
	newConfig.Comics, errs[7] = parseMediaConfigs(c, "comics")

	if err := errors.Join(errs[:]...); err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Configuration validation failed: ", err.Error()),
				"danger",
			),
		)

		return
	}

	renamed := renamedMediaGroups(c)

	lists, listNames, refused := renamedMediaLists(c)
	if refused != "" {
		c.String(http.StatusOK, renderAlert(logger.JoinStrings("Not saved: ", refused), "danger"))

		return
	}

	if err := config.UpdateMediaCfg(&newConfig, renamed, listNames); err != nil {
		c.String(
			http.StatusOK,
			renderAlert("Failed to update: "+err.Error(), "danger"),
		)

		return
	}

	// Before the jobs start again: an import would add the titles of a
	// renamed list a second time.
	err := database.RenameMediaGroups(renamed, lists)

	scheduler.Reload()

	var names strings.Builder

	for i := range mediaGroupKinds {
		names.WriteString(oldNameUpdates(c, mediaGroupKinds[i].row()))
	}

	names.WriteString(oldListNameUpdates(c))

	if err != nil {
		c.String(http.StatusOK, logger.JoinStrings(renderAlert(logger.JoinStrings(
			"Media configuration saved, but what is stored under the old names of the renamed groups and lists stayed there: ",
			err.Error(), ". Rename them back and try again.",
		), "warning"), names.String()))

		return
	}

	if len(lists) > 0 {
		refreshMediaCaches()
		clearShareCache()
	}

	if len(renamed) > 0 {
		// Sessions and app logins carry the groups the account sees.
		sessionStore.renameGroups(renamed)
		clearClientLogins()
		clearShareCache()
		clearAgeCache()
	}

	c.String(http.StatusOK, logger.JoinStrings(
		renderAlert("Media configuration updated successfully", "success"),
		names.String(),
	))
}

// mediaGroupKind is a kind of media group whose renames are followed: its
// name in the media form and the prefix of its groups.
type mediaGroupKind struct{ form, prefix string }

func (k mediaGroupKind) row() string {
	return logger.JoinStrings("media_main_", k.form, "_")
}

var mediaGroupKinds = []mediaGroupKind{
	{"movies", "movie_"},
	{"series", "serie_"},
	{"books", "book_"},
	{"audiobooks", "audiobook_"},
	{"music", "music_"},
	{"comics", config.ComicPrefix},
	{"pictures", config.PicturePrefix},
	{"games", config.GamePrefix},
}

func savedMediaGroup(prefix, name string) bool {
	switch prefix {
	case config.PicturePrefix:
		return config.GetSettingsPicture(name) != nil
	case config.GamePrefix:
		return config.GetSettingsGame(name) != nil
	}

	return config.GetSettingsMedia(logger.JoinStrings(prefix, name)) != nil
}

// renamedMediaGroups are the media form's renamed groups, old to new name
// (movie_EN).
func renamedMediaGroups(c *gin.Context) map[string]string {
	out := make(map[string]string)

	for i := range mediaGroupKinds {
		k := mediaGroupKinds[i]
		renamed := renamedRows(c, k.row(), func(name string) bool {
			return savedMediaGroup(k.prefix, name)
		})

		for from, to := range renamed {
			out[logger.JoinStrings(k.prefix, from)] = logger.JoinStrings(k.prefix, to)
		}
	}

	return out
}

// mediaListRows calls fn for every group in the media form: its kind and the
// prefixes of its fields and of its list rows.
func mediaListRows(c *gin.Context, fn func(k mediaGroupKind, group, lists string)) {
	for i := range mediaGroupKinds {
		k := mediaGroupKinds[i]

		indexes := formRowIndexes(c.Request.PostForm, k.row(), "_Name")
		for j := range indexes {
			fn(k, logger.JoinStrings(k.row(), indexes[j]),
				logger.JoinStrings("media_", k.form, "_", indexes[j], "_lists_"))
		}
	}
}

// renamedMediaLists are the media form's renamed lists: for the database, and
// for the settings old to new name by group (its new name). refused says why
// they can't be renamed now.
func renamedMediaLists(
	c *gin.Context,
) (lists []database.ListRename, names map[string]map[string]string, refused string) {
	names = make(map[string]map[string]string)

	mediaListRows(c, func(k mediaGroupKind, group, rows string) {
		oldGroup := logger.JoinStrings(k.prefix, c.PostForm(logger.JoinStrings(group, "_OldName")))

		cfgp := config.GetSettingsMedia(oldGroup)
		if cfgp == nil || refused != "" {
			return
		}

		renamed := renamedRows(c, rows, func(name string) bool { return hasMediaList(cfgp, name) })
		if len(renamed) == 0 {
			return
		}

		if job := runningGroupJob(oldGroup); job != "" {
			refused = runningJobRefusal(job)

			return
		}

		newGroup := logger.JoinStrings(k.prefix, c.PostForm(logger.JoinStrings(group, "_Name")))
		names[newGroup] = renamed

		for from, to := range renamed {
			l := database.ListRename{Group: newGroup, From: from, To: to}

			for _, other := range configCheckGroups() {
				if other.NamePrefix == cfgp.NamePrefix || !hasMediaList(other, from) {
					continue
				}

				if other.IsType == cfgp.IsType {
					refused = logger.JoinStrings(
						"the list ", from, " can't be renamed: ", other.NamePrefix,
						" has a list of the same name, and the entries of the two can't be told apart.",
					)
				}

				l.SharedAuthors = l.SharedAuthors ||
					k.prefix == "book_" && other.IsType == config.MediaTypeAudiobook ||
					k.prefix == "audiobook_" && other.IsType == config.MediaTypeBook
			}

			lists = append(lists, l)
		}
	})

	return lists, names, refused
}

func hasMediaList(cfgp *config.MediaTypeConfig, name string) bool {
	return slices.ContainsFunc(cfgp.Lists, func(l config.MediaListsConfig) bool {
		return strings.EqualFold(l.Name, name)
	})
}

// oldListNameUpdates are the lists' new saved names, for the page that saved
// them.
func oldListNameUpdates(c *gin.Context) string {
	var b strings.Builder

	mediaListRows(c, func(_ mediaGroupKind, _, rows string) {
		b.WriteString(oldNameUpdates(c, rows))
	})

	return b.String()
}

// runningGroupJob is the name of a running job of the media group, "" for
// none: it works with the old names until it ends.
func runningGroupJob(group string) string {
	for _, q := range worker.GetQueues() {
		if !q.Started.IsZero() && (strings.EqualFold(q.Cfgpstr, group) || strings.Contains(
			strings.ToLower(logger.JoinStrings("_", q.Name, "_")),
			strings.ToLower(logger.JoinStrings("_", group, "_")),
		)) {
			return q.Name
		}
	}

	return ""
}

func runningJobRefusal(job string) string {
	return logger.JoinStrings(
		"the job ", job, " is running and would go on with the old name. ",
		"Wait until it has ended or cancel it on the Queue page, then save again.",
	)
}

// refreshMediaCaches reads the cached entries with their lists again.
func refreshMediaCaches() {
	seen := make(map[uint]bool)

	for _, cfgp := range configCheckGroups() {
		if !seen[cfgp.IsType] {
			seen[cfgp.IsType] = true

			database.RefreshMediaCacheList(cfgp.IsType, true)
		}
	}
}

// HandleDownloaderConfigUpdate handles downloader configuration updates.
func HandleDownloaderConfigUpdate(c *gin.Context) {
	// Parse configs using dedicated parser function
	configs, err := parseDownloaderConfigs(c)
	if err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to parse downloader configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	// Save configs using dedicated save function
	if err := saveDownloaderConfigs(configs); err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to save downloader configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	c.String(
		http.StatusOK,
		renderAlert("Downloader configuration updated successfully!", "success"),
	)
}

// HandleListsConfigUpdate handles lists configuration updates.
func HandleListsConfigUpdate(c *gin.Context) {
	// Parse configs using dedicated parser function
	configs, err := parseListsConfigs(c)
	if err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to parse lists configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	renamed := renamedRows(c, "lists_", func(name string) bool {
		return config.GetSettingsList(name) != nil
	})

	if err := config.UpdateLists(configs, renamed); err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to save lists configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	if err := database.RenameFeeds(renamed); err != nil {
		logger.Logtype("error", 0).Err(err).Msg("Lists: last seen feed entries of the renamed lists")
	}

	c.String(http.StatusOK, logger.JoinStrings(
		renderAlert("Lists configuration updated successfully!", "success"),
		oldNameUpdates(c, "lists_"),
	))
}

// HandleIndexersConfigUpdate handles indexers configuration updates.
func HandleIndexersConfigUpdate(c *gin.Context) {
	// Parse configs using dedicated parser function
	configs, err := parseIndexersConfigs(c)
	if err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to parse indexer configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	// Save configs using dedicated save function
	if err := saveIndexersConfigs(configs); err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to save indexer configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	c.String(http.StatusOK, renderAlert("Indexer configuration updated successfully!", "success"))
}

// HandlePathsConfigUpdate handles paths configuration updates.
func HandlePathsConfigUpdate(c *gin.Context) {
	// Parse configs using dedicated parser function
	configs, err := parsePathsConfigs(c)
	if err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to parse paths configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	// Save configs using dedicated save function
	if err := savePathsConfigs(configs); err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to save paths configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	c.String(http.StatusOK, renderAlert("Paths configuration updated successfully!", "success"))
}

// HandleNotificationConfigUpdate handles notification configuration updates.
func HandleNotificationConfigUpdate(c *gin.Context) {
	// Parse configs using dedicated parser function
	configs, err := parseNotificationConfigs(c)
	if err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to parse notification configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	// Save configs using dedicated save function
	if err := saveNotificationConfigs(configs); err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to save notification configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	c.String(
		http.StatusOK,
		renderAlert("Notification configuration updated successfully!", "success"),
	)
}

// HandleRegexConfigUpdate handles regex configuration updates.
func HandleRegexConfigUpdate(c *gin.Context) {
	// Parse configs using dedicated parser function
	configs, err := parseRegexConfigs(c)
	if err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to parse regex configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	// Save configs using dedicated save function
	if err := saveRegexConfigs(configs); err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				logger.JoinStrings("Failed to save regex configuration: ", err.Error()),
				"danger",
			),
		)

		return
	}

	c.String(http.StatusOK, renderAlert("Regex configuration updated successfully!", "success"))
}

// HandleQualityConfigUpdate handles quality configuration updates.
func HandleQualityConfigUpdate(c *gin.Context) {
	const rows = "quality_main_"

	configs, err := parseQualityConfigs(c)
	if err != nil {
		c.String(http.StatusOK, renderAlert(
			logger.JoinStrings("Configuration validation failed: ", err.Error()), "danger",
		))

		return
	}

	renamed := renamedRows(c, rows, func(name string) bool {
		return config.GetSettingsQuality(name) != nil
	})

	for from := range renamed {
		uses := config.TemplateUses("quality", from)
		for i := range uses {
			if job := runningGroupJob(uses[i].Owner); job != "" {
				c.String(http.StatusOK, renderAlert(
					logger.JoinStrings("Not saved: ", runningJobRefusal(job)), "danger",
				))

				return
			}
		}
	}

	if err := config.UpdateQualities(configs, renamed); err != nil {
		c.String(http.StatusOK, renderAlert(
			logger.JoinStrings("Failed to save quality configuration: ", err.Error()), "danger",
		))

		return
	}

	names := oldNameUpdates(c, rows)

	if err := database.RenameQualities(renamed); err != nil {
		c.String(http.StatusOK, logger.JoinStrings(renderAlert(logger.JoinStrings(
			"Quality configuration saved, but the entries and files keep the old names of the renamed qualities: ",
			err.Error(), ". Rename them back and try again.",
		), "warning"), names))

		return
	}

	if len(renamed) > 0 {
		refreshMediaCaches()
	}

	c.String(http.StatusOK, logger.JoinStrings(
		renderAlert("QUALITY configuration updated successfully!", "success"), names,
	))
}

// HandleSchedulerConfigUpdate handles scheduler configuration updates.
func HandleSchedulerConfigUpdate(c *gin.Context) {
	handleConfigUpdate(c, "scheduler", parseSchedulerConfigs, saveSchedulerConfigs)
}

// validateSchedulerConfig validates scheduler configuration

// HandleConfigUpdate - consolidated handler for all config update routes.
// If called with ?backup=1 (the "Backup & Save Configuration" button), it
// copies the current config.toml to ./backup/ before making any change, so a
// bad edit can be rolled back manually.
func HandleConfigUpdate(c *gin.Context) {
	configType := c.Param("configtype")

	if c.Query("backup") == "1" {
		if _, err := config.BackupConfig(); err != nil {
			c.String(
				http.StatusOK,
				renderAlert(
					logger.JoinStrings("Backup failed, configuration NOT saved: ", err.Error()),
					"danger",
				),
			)

			return
		}
	}

	switch configType {
	case "general":
		HandleGeneralConfigUpdate(c)
	case "imdb":
		HandleImdbConfigUpdate(c)
	case "quality":
		HandleQualityConfigUpdate(c)
	case "downloader":
		HandleDownloaderConfigUpdate(c)
	case "indexer":
		HandleIndexersConfigUpdate(c)
	case "list":
		HandleListsConfigUpdate(c)
	case "media":
		HandleMediaConfigUpdate(c)
	case "path":
		HandlePathsConfigUpdate(c)
	case "notification":
		HandleNotificationConfigUpdate(c)
	case "regex":
		HandleRegexConfigUpdate(c)
	case "export":
		HandleExportConfigUpdate(c)
	case "sites":
		HandleSitesConfigUpdate(c)
	case "backup":
		HandleBackupConfigUpdate(c)
	case "conversion":
		HandleConversionConfigUpdate(c)
	case "scheduler":
		HandleSchedulerConfigUpdate(c)
	default:
		c.String(http.StatusNotFound, renderAlert("Configuration type not found", "danger"))
	}
}

// HandleTestParse handles test parsing requests.
func HandleTestParse(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		c.String(
			http.StatusOK,
			renderAlert(logger.JoinStrings("Failed to parse form data: ", err.Error()), "danger"),
		)

		return
	}

	filename := c.PostForm("testparse_Filename")
	configKey := c.PostForm("testparse_ConfigKey")
	qualityKey := c.PostForm("testparse_QualityKey")
	usePath := formBool(c.PostForm("testparse_UsePath"))
	useFolder := formBool(c.PostForm("testparse_UseFolder"))

	if filename == "" {
		c.String(http.StatusOK, renderAlert("Please enter a filename to parse", "warning"))

		return
	}

	// Game groups aren't media configs (no jobs run for them).
	if name, ok := strings.CutPrefix(configKey, config.GamePrefix); ok {
		if g := config.GetSettingsGame(name); g != nil {
			c.String(http.StatusOK, renderGameParseResults(filename, g, configKey, qualityKey))

			return
		}
	}

	// Get configuration objects
	cfgp := config.GetSettingsMedia(configKey)
	if cfgp == nil {
		c.String(
			http.StatusOK,
			renderAlert(fmt.Sprintf("Config key %s not found", configKey), "danger"),
		)

		return
	}

	quality := config.GetSettingsQuality(qualityKey)
	if quality == nil {
		c.String(
			http.StatusOK,
			renderAlert(fmt.Sprintf("Quality key %s not found", qualityKey), "danger"),
		)

		return
	}

	if !slices.Contains(configQualityProfiles(cfgp), qualityKey) {
		c.String(
			http.StatusOK,
			renderAlert(
				fmt.Sprintf("Quality %s is not configured for %s", qualityKey, configKey),
				"danger",
			),
		)

		return
	}

	// Parse the file
	m := parser_v2.ParseFile(filename, usePath, useFolder, cfgp, -1)
	if m == nil {
		c.String(http.StatusOK, renderAlert("ParseFile returned nil - parsing failed", "danger"))

		return
	}

	defer m.Close()

	// Get database IDs and quality mapping. A failed ID lookup still leaves the
	// parsed fields worth showing, so report it alongside them.
	dbidErr := parser.GetDBIDs(m, cfgp, true, false)
	parser.GetPriorityMapQual(m, cfgp, quality, false, true)

	out := renderParseResults(m, filename, configKey, qualityKey)
	if dbidErr != nil {
		out = logger.JoinStrings(
			renderAlert(
				logger.JoinStrings("Database ID lookup failed: ", dbidErr.Error()),
				"warning",
			),
			out,
		)
	}

	c.String(http.StatusOK, out)
}

// HandleTraktAuth handles Trakt authentication requests.
func HandleTraktAuth(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		c.String(
			http.StatusOK,
			renderAlert(logger.JoinStrings("Failed to parse form data: ", err.Error()), "danger"),
		)

		return
	}

	action := c.PostForm("action")
	if action == "" {
		// Try to get from JSON body
		var reqData map[string]string

		if err := c.ShouldBindJSON(&reqData); err == nil {
			action = reqData["action"]
		}
	}

	switch action {
	case "save_keys":
		handleSaveTraktKeys(c)
	case "get_url":
		handleGetTraktAuthURL(c)
	case "store_token":
		handleStoreTraktToken(c)
	case "refresh_token":
		handleRefreshTraktToken(c)
	case "revoke_token":
		handleRevokeTraktToken(c)
	case "test_api":
		handleTestTraktAPI(c)
	default:
		c.String(http.StatusOK, renderAlert("Invalid action specified", "danger"))
	}
}

// handleGetTraktAuthURL generates and returns the Trakt authorization URL.
func handleGetTraktAuthURL(c *gin.Context) {
	// Check if Trakt is configured
	if !traktReady() {
		c.String(
			http.StatusOK,
			renderAlert(
				"Enter the Trakt application in step 1 first",
				"danger",
			),
		)

		return
	}

	// Get the authorization URL
	authURL := traktAuthURL()
	if authURL == "" {
		c.String(http.StatusOK, renderAlert("Failed to generate authorization URL", "danger"))

		return
	}

	result := html.Div(
		html.Class("card border-0 shadow-sm border-info mb-4"),

		html.Div(
			html.Class("card-header border-0 bg-info-subtle"),
			html.Div(
				html.Class("d-flex align-items-center"),
				html.Span(
					html.Class("badge bg-info me-3"),
					html.I(html.Class("fas fa-link me-1")),
					gomponents.Text("Generated"),
				),
				html.H5(
					html.Class("card-title mb-0 text-info fw-bold"),
					gomponents.Text("Authorization URL Generated"),
				),
			),
		),
		html.Div(
			html.Class("card-body"),
			html.Div(
				html.Class("card border-0 shadow-sm border-primary mb-4"),
				html.Div(
					html.Class("card-header border-0 bg-primary-subtle"),
					html.Div(
						html.Class("d-flex align-items-center justify-content-between"),
						html.Div(
							html.Class("d-flex align-items-center"),
							html.Span(
								html.Class("badge bg-primary me-3"),
								html.I(html.Class("fas fa-link me-1")),
								gomponents.Text("Generated"),
							),
							html.H5(
								html.Class("card-title mb-0 text-primary fw-bold"),
								gomponents.Text("Authorization URL Generated"),
							),
						),
						html.Span(
							html.Class("badge bg-primary"),
							html.I(html.Class("fas fa-external-link-alt me-1")),
							gomponents.Text("Ready"),
						),
					),
				),
				html.Div(
					html.Class("card-body text-center"),
					html.P(
						html.Class("mb-3"),
						html.Style("color: var(--bs-body-color);"),
						gomponents.Text(
							"Click the button below to authorize this application on Trakt.tv:",
						),
					),
					html.P(html.Class("mb-0"),
						html.A(
							html.Href(authURL),
							html.Target("_blank"),
							html.Class("btn btn-primary btn-lg shadow-sm"),
							html.Style("border-radius: 8px; padding: 0.75rem 2rem;"),
							html.I(html.Class("fas fa-external-link-alt me-2")),
							gomponents.Text("Open Trakt Authorization Page"),
						),
					),
				),
			),

			html.Details(
				html.Class("mt-3"),
				html.Summary(
					html.Class("btn btn-outline-secondary btn-sm mb-2"),
					html.Style("border-radius: 6px;"),
					html.I(html.Class("fas fa-copy me-1")),
					gomponents.Text("Or copy URL manually"),
				),
				html.Div(
					html.Class("card border-0 mt-2"),
					html.Style("background: var(--bs-tertiary-bg); border-radius: 6px;"),
					html.Div(
						html.Class("card-body p-3"),
						html.Label(
							html.Class("form-label small fw-bold text-muted mb-2"),
							gomponents.Text("Authorization URL:"),
						),
						html.Textarea(
							html.Class("form-control"),
							html.Style(
								"background: var(--bs-body-bg); border: 1px solid var(--bs-border-color); border-radius: 6px; font-family: monospace; font-size: 0.875rem;",
							),
							gomponents.Attr("readonly", "true"),
							gomponents.Attr("rows", "3"),
							gomponents.Text(authURL),
						),
					),
				),
			),

			html.Div(
				html.Class("card border-0 mt-3 mb-0"),
				html.Style("background-color: rgba(13, 110, 253, 0.1); border-radius: 8px;"),
				html.Div(
					html.Class("card-body p-3"),
					html.Div(
						html.Class("d-flex align-items-start"),
						html.I(
							html.Class("fas fa-info-circle me-2 mt-1"),
							html.Style("color: #0d6efd; font-size: 0.9rem;"),
						),
						html.Small(
							html.Style("color: var(--bs-body-color); line-height: 1.4;"),
							html.Strong(gomponents.Text("Next Step: ")),
							gomponents.Text(
								"When Trakt sends you back to this server, you are done. Otherwise copy the address your browser ends on into Step 3.",
							),
						),
					),
				),
			),
		),
	)

	c.String(http.StatusOK, renderComponentToString(result))
}

// handleStoreTraktToken stores the Trakt token using the authorization code.
func handleStoreTraktToken(c *gin.Context) {
	authCode := traktCodeOf(c.PostForm("trakt_AuthCode"))
	if authCode == "" {
		c.String(http.StatusOK, renderAlert("Please enter the authorization code", "warning"))

		return
	}

	// Exchange code for token
	token, tokenErr := traktExchangeCode(c.Request.Context(), authCode)
	if tokenErr != nil || token == nil || token.AccessToken == "" {
		msg := "Failed to exchange authorization code for token. Please check the code and try again."
		if tokenErr != nil {
			msg = logger.JoinStrings(msg, " Error: ", tokenErr.Error())
		}

		c.String(http.StatusOK, renderAlert(msg, "danger"))

		return
	}

	result := html.Div(
		html.Class("card border-0 shadow-sm border-success mb-4"),

		html.Div(
			html.Class("card-header border-0 bg-success-subtle"),
			html.Div(
				html.Class("d-flex align-items-center"),
				html.Span(
					html.Class("badge bg-success me-3"),
					html.I(html.Class("fas fa-check-circle me-1")),
					gomponents.Text("Success"),
				),
				html.H5(
					html.Class("card-title mb-0 text-success fw-bold"),
					gomponents.Text("Trakt Authentication Successful!"),
				),
			),
		),

		html.Div(
			html.Class("card-body"),

			html.Div(
				html.Class("card border-0 mb-3"),
				html.Style("background: rgba(40, 167, 69, 0.05); border-radius: 8px;"),
				html.Div(
					html.Class("card-body p-3"),
					html.P(
						html.Class("mb-3"),
						html.Style("color: var(--bs-body-color);"),
						gomponents.Text(
							"Your Trakt token has been stored successfully. The application now has access to your Trakt account.",
						),
					),

					html.Div(
						html.Class("row g-2"),
						html.Div(
							html.Class("col-sm-4"),
							html.Div(
								html.Class("card border-0"),
								html.Style(
									"background: rgba(40, 167, 69, 0.1); border-radius: 6px;",
								),
								html.Div(
									html.Class("card-body p-2 text-center"),
									html.I(
										html.Class("fas fa-key mb-1"),
										html.Style("color: #28a745;"),
									),
									html.Div(
										html.Class("small fw-bold text-muted"),
										gomponents.Text("Access Token"),
									),
									html.Div(
										html.Class("small"),
										html.Style("font-family: monospace;"),
										gomponents.Text(
											logger.JoinStrings(token.AccessToken[:min(len(token.AccessToken), 20)], "..."),
										),
									),
								),
							),
						),
						html.Div(
							html.Class("col-sm-4"),
							html.Div(
								html.Class("card border-0"),
								html.Style(
									"background: rgba(40, 167, 69, 0.1); border-radius: 6px;",
								),
								html.Div(
									html.Class("card-body p-2 text-center"),
									html.I(
										html.Class("fas fa-tag mb-1"),
										html.Style("color: #28a745;"),
									),
									html.Div(
										html.Class("small fw-bold text-muted"),
										gomponents.Text("Token Type"),
									),
									html.Div(html.Class("small"), gomponents.Text(token.TokenType)),
								),
							),
						),
						html.Div(
							html.Class("col-sm-4"),
							html.Div(
								html.Class("card border-0"),
								html.Style(
									"background: rgba(40, 167, 69, 0.1); border-radius: 6px;",
								),
								html.Div(
									html.Class("card-body p-2 text-center"),
									html.I(
										html.Class("fas fa-calendar-alt mb-1"),
										html.Style("color: #28a745;"),
									),
									html.Div(
										html.Class("small fw-bold text-muted"),
										gomponents.Text("Expiry"),
									),
									html.Div(html.Class("small"), gomponents.Text(func() string {
										if token.Expiry.IsZero() {
											return "Never"
										}

										return token.Expiry.Format("2006-01-02 15:04:05")
									}())),
								),
							),
						),
					),
				),
			),

			html.Div(
				html.Class("text-center"),
				html.Button(
					html.Class("btn btn-success shadow-sm"),
					html.Style("border-radius: 8px; padding: 0.5rem 1.5rem;"),
					html.I(html.Class("fas fa-sync-alt me-2")),
					gomponents.Text("Reload Page"),
					gomponents.Attr("onclick", "window.location.reload()"),
				),
			),
		),
	)

	c.String(http.StatusOK, renderComponentToString(result))
}

// handleRefreshTraktToken refreshes the current Trakt token.
func handleRefreshTraktToken(c *gin.Context) {
	if !traktReady() {
		c.String(
			http.StatusOK,
			renderAlert("The token can't be refreshed: enter the Trakt application in step 1 first.", "danger"),
		)

		return
	}

	provider := providers.GetTrakt()

	currentToken := traktToken()
	if provider == nil || currentToken == nil || currentToken.RefreshToken == "" {
		c.String(
			http.StatusOK,
			renderAlert("No refresh token available. Please re-authenticate.", "danger"),
		)

		return
	}

	// Attempt to refresh the token
	newToken, err := provider.RefreshToken(c.Request.Context(), currentToken.RefreshToken)
	if err != nil {
		c.String(
			http.StatusOK,
			renderAlert(
				fmt.Sprintf("Failed to refresh token: %v. Please re-authenticate if needed.", err),
				"danger",
			),
		)

		return
	}

	// Success message with new token info
	message := "Token refreshed successfully! New token expires: " + func() string {
		if newToken.Expiry.IsZero() {
			return "Never"
		}

		return newToken.Expiry.Format("2006-01-02 15:04:05")
	}()

	c.String(http.StatusOK, renderAlert(message, "success"))
}

// handleRevokeTraktToken revokes the current Trakt token.
func handleRevokeTraktToken(c *gin.Context) {
	if provider := providers.GetTrakt(); provider != nil {
		_ = provider.RevokeToken(c.Request.Context(), "")
	}

	result := html.Div(
		html.Class("card border-0 shadow-sm border-success mb-4"),

		html.Div(
			html.Class("card-header border-0 bg-success-subtle"),
			html.Div(
				html.Class("d-flex align-items-center"),
				html.Span(
					html.Class("badge bg-success me-3"),
					html.I(html.Class("fas fa-user-times me-1")),
					gomponents.Text("Revoked"),
				),
				html.H5(
					html.Class("card-title mb-0 text-success fw-bold"),
					gomponents.Text("Trakt Token Revoked"),
				),
			),
		),

		html.Div(
			html.Class("card-body"),

			html.Div(
				html.Class("card border-0 mb-3"),
				html.Style("background: rgba(40, 167, 69, 0.05); border-radius: 8px;"),
				html.Div(
					html.Class("card-body p-3 text-center"),
					html.I(
						html.Class("fas fa-shield-alt mb-2"),
						html.Style("color: #28a745; font-size: 2rem;"),
					),
					html.P(
						html.Class("mb-0"),
						html.Style("color: var(--bs-body-color);"),
						gomponents.Text(
							"Your Trakt authentication has been revoked successfully. The application no longer has access to your Trakt account.",
						),
					),
				),
			),

			html.Div(
				html.Class("text-center"),
				html.Button(
					html.Class("btn btn-success shadow-sm"),
					html.Style("border-radius: 8px; padding: 0.5rem 1.5rem;"),
					html.I(html.Class("fas fa-sync-alt me-2")),
					gomponents.Text("Reload Page"),
					gomponents.Attr("onclick", "window.location.reload()"),
				),
			),
		),
	)

	c.String(http.StatusOK, renderComponentToString(result))
}

// handleTestTraktAPI tests the Trakt API connection.
func handleTestTraktAPI(c *gin.Context) {
	token := traktToken()
	if token == nil || token.AccessToken == "" {
		c.String(http.StatusOK, renderAlert("No valid Trakt token available", "danger"))

		return
	}

	movies, testErr := traktTrendingMovies(20*time.Second, 5)

	if len(movies) == 0 {
		msg := "API test failed - no movies returned. Check your network connection and token validity."
		if testErr != nil {
			msg = logger.JoinStrings(msg, " Error: ", testErr.Error())
		}

		c.String(http.StatusOK, renderAlert(msg, "danger"))

		return
	}

	var movieRows []gomponents.Node

	for movyIndex := range movies {
		movie := &movies[movyIndex]

		movieRows = append(movieRows,
			html.Tr(
				html.Td(gomponents.Text(strconv.Itoa(movyIndex+1))),
				html.Td(gomponents.Text(movie.Title)),
				html.Td(gomponents.Text(strconv.Itoa(movie.Year))),
				html.Td(gomponents.Text(movie.IMDbID)),
				html.Td(gomponents.Text(strconv.Itoa(movie.ID))),
			),
		)
	}

	result := html.Div(
		html.Class("card border-0 shadow-sm border-success mb-4"),

		html.Div(
			html.Class("card-header border-0 bg-success-subtle"),
			html.Div(
				html.Class("d-flex align-items-center"),
				html.Span(
					html.Class("badge bg-success me-3"),
					html.I(html.Class("fas fa-check-circle me-1")),
					gomponents.Text("API Test"),
				),
				html.H5(
					html.Class("card-title mb-0 text-success fw-bold"),
					gomponents.Text("Trakt API Test Successful!"),
				),
			),
		),

		html.Div(
			html.Class("card-body"),

			html.Div(
				html.Class("card border-0 mb-3"),
				html.Style("background: rgba(40, 167, 69, 0.05); border-radius: 8px;"),
				html.Div(
					html.Class("card-body p-3"),
					html.P(
						html.Class("mb-3"),
						html.Style("color: var(--bs-body-color);"),
						gomponents.Text(
							fmt.Sprintf(
								"Successfully retrieved %d popular movies from Trakt:",
								len(movies),
							),
						),
					),

					html.Div(
						html.Class("table-responsive"),
						html.Table(
							html.Class("table table-hover table-sm mb-0"),
							html.Style("background: transparent;"),
							html.THead(
								html.Class("table-success"),
								html.Tr(
									html.Th(
										html.Style("border-top: none; color: #28a745;"),
										gomponents.Text("#"),
									),
									html.Th(
										html.Style("border-top: none; color: #28a745;"),
										gomponents.Text("Title"),
									),
									html.Th(
										html.Style("border-top: none; color: #28a745;"),
										gomponents.Text("Year"),
									),
									html.Th(
										html.Style("border-top: none; color: #28a745;"),
										gomponents.Text("IMDB ID"),
									),
									html.Th(
										html.Style("border-top: none; color: #28a745;"),
										gomponents.Text("Trakt ID"),
									),
								),
							),
							html.TBody(gomponents.Group(movieRows)),
						),
					),
				),
			),
		),
	)

	c.String(http.StatusOK, renderComponentToString(result))
}
