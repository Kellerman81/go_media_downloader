package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
)

// Common HTTP status codes and strings.
const (
	StrStarted     = "started"
	StrOK          = "ok"
	StrNothingDone = "Nothing Done"
	StrTotal       = "total"
	StrError       = "error"
	StrJobLower    = "job"
	StrID          = "id"
	StrLimit       = "limit"
	StrPage        = "page"
	StrOrder       = "order"
	StrName        = "name"
	StrApikey      = "apikey"
)

// PaginationParams holds common pagination parameters.
type PaginationParams struct {
	Limit  uint
	Offset uint
	Page   int
	Order  string
}

// StandardResponse represents a standard API response structure.
type StandardResponse struct {
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
	Total int    `json:"total,omitempty"`
}

// parsePaginationParams extracts pagination parameters from request.
func parsePaginationParams(ctx *gin.Context) PaginationParams {
	var (
		params      PaginationParams
		limit, page int
	)

	if queryParam, ok := ctx.GetQuery(StrLimit); ok && queryParam != "" {
		limit, _ = strconv.Atoi(queryParam)
		if limit > 0 {
			params.Limit = uint(limit)
		}
	}

	if limit > 0 {
		if queryParam, ok := ctx.GetQuery(StrPage); ok && queryParam != "" {
			page, _ = strconv.Atoi(queryParam)

			params.Page = page
			if page >= 2 {
				params.Offset = uint((page - 1) * limit)
			}
		}
	}

	if queryParam, ok := ctx.GetQuery(StrOrder); ok && queryParam != "" {
		if isSafeOrderClause(queryParam) {
			params.Order = queryParam
		}
	}

	return params
}

// Page-size bounds for list endpoints over tables that are too large to
// return unpaginated (dbbooks, dbaudiobooks, dbalbums, dbartists).
const (
	defaultListLimit = 100
	maxListLimit     = 1000
)

// boundPagination applies defaultListLimit when no limit was requested and
// caps the limit at maxListLimit, keeping the offset consistent with Page.
func boundPagination(params *PaginationParams) {
	switch {
	case params.Limit == 0:
		params.Limit = defaultListLimit
	case params.Limit > maxListLimit:
		params.Limit = maxListLimit
	default:
		return
	}

	params.Offset = 0
	if params.Page >= 2 {
		params.Offset = uint(params.Page-1) * params.Limit
	}
}

// orderClauseRegex allowlists a plain `ORDER BY` fragment: one or more
// column names (optionally dotted, e.g. "dbmovies.title"), each optionally
// followed by ASC/DESC, comma-separated. Column names can't be bound as SQL
// parameters (`?` only binds values), and every caller of
// parsePaginationParams concatenates params.Order directly into a raw SQL
// string - without this allowlist, a caller with nothing more than a valid
// apikey could inject arbitrary SQL through the ?order= query parameter
// (blind/boolean-based injection via subqueries, or a DoS via an expensive
// Cartesian-product subquery).
var orderClauseRegex = regexp.MustCompile(
	`(?i)^[a-z_][a-z0-9_]*(\.[a-z_][a-z0-9_]*)?(\s+(asc|desc))?(\s*,\s*[a-z_][a-z0-9_]*(\.[a-z_][a-z0-9_]*)?(\s+(asc|desc))?)*$`,
)

// isSafeOrderClause reports whether s is safe to concatenate directly into
// an `ORDER BY` SQL clause - see orderClauseRegex.
func isSafeOrderClause(s string) bool {
	return orderClauseRegex.MatchString(strings.TrimSpace(s))
}

// buildQuery creates a database query with pagination.
func buildQuery(params PaginationParams) database.Querywithargs {
	query := database.Querywithargs{}
	if params.Limit > 0 {
		query.Limit = params.Limit
		query.Offset = int(params.Offset)
	}

	if params.Order != "" {
		query.OrderBy = params.Order
	}

	return query
}

// buildQueryWithWhere creates a database query with pagination and where clause.
func buildQueryWithWhere(params PaginationParams, where string) database.Querywithargs {
	query := buildQuery(params)

	query.Where = where
	return query
}

// sendJSONResponse sends a standardized JSON response.
func sendJSONResponse(ctx *gin.Context, status int, data any, total ...int) {
	response := StandardResponse{Data: data}
	if len(total) > 0 {
		response.Total = total[0]
	}

	ctx.JSON(status, response)
}

// sendJSONError sends a standardized JSON error response.
func sendJSONError(ctx *gin.Context, status int, message string) {
	ctx.JSON(status, StandardResponse{Error: message})
}

// sendSuccess sends a standardized success response.
func sendSuccess(ctx *gin.Context, message string) {
	sendJSONResponse(ctx, http.StatusOK, message)
}

// sendNotFound sends a standardized 404 response.
func sendNotFound(ctx *gin.Context, message string) {
	sendJSONError(ctx, http.StatusNotFound, message)
}

// sendBadRequest sends a standardized 400 response.
func sendBadRequest(ctx *gin.Context, message string) {
	sendJSONError(ctx, http.StatusBadRequest, message)
}

// sendUnauthorized sends a standardized 401 response.
func sendUnauthorized(ctx *gin.Context, message string) {
	sendJSONError(ctx, http.StatusUnauthorized, message)
}

// sendForbidden sends a standardized 403 response.
func sendForbidden(ctx *gin.Context, message string) {
	sendJSONError(ctx, http.StatusForbidden, message)
}

// handleDBError handles database operation errors consistently.
func handleDBError(ctx *gin.Context, err error, successMessage string) {
	if err != nil {
		sendForbidden(ctx, err.Error())
	} else {
		sendSuccess(ctx, successMessage)
	}
}

// validateJobParam validates if a job parameter is in the allowed list.
func validateJobParam(job string, allowedJobs string) bool {
	allowedList := make(map[string]bool)
	items := splitAndTrim(allowedJobs, ",")

	for itemIndex := range items {
		allowedJob := items[itemIndex]

		allowedList[allowedJob] = true
	}

	return allowedList[job]
}

// splitAndTrim splits a string by delimiter and trims whitespace.
func splitAndTrim(s, delimiter string) []string {
	parts := make([]string, 0)
	for part := range strings.SplitSeq(s, delimiter) {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}

	return parts
}

// getParamID extracts and validates an ID parameter.
func getParamID(ctx *gin.Context, paramName string) (string, bool) {
	id := ctx.Param(paramName)
	if id == "" {
		sendBadRequest(ctx, logger.JoinStrings("Invalid or missing ", paramName))

		return "", false
	}

	return id, true
}

// bindJSONWithValidation binds JSON request body with error handling.
func bindJSONWithValidation(ctx *gin.Context, obj any) bool {
	if err := ctx.ShouldBindJSON(obj); err != nil {
		sendBadRequest(ctx, err.Error())

		return false
	}

	return true
}

// handleDBInsertOrUpdate handles database insert/update operations with consistent response.
func handleDBInsertOrUpdate(ctx *gin.Context, result sql.Result, err error, isInsert bool) {
	if err != nil {
		sendForbidden(ctx, err.Error())

		return
	}

	var rows int64

	if isInsert {
		rows, _ = result.LastInsertId()
	} else {
		rows, _ = result.RowsAffected()
	}

	sendJSONResponse(ctx, http.StatusOK, rows)
}

// buildChartDateURL constructs the date-specific chart URL by formatting the
// supplied date according to cfg.ChartDateFormat and substituting the {date}
// placeholder in cfg.ChartDateURLPattern.
//
// ChartDateFormat semantics:
//   - "" or "timestamp_ms" → Unix millisecond timestamp (offiziellecharts.de)
//   - "timestamp"          → Unix second timestamp
//   - anything else        → Go time.Format layout (e.g. "20060102" for officialcharts.com)
//
// Returns an error when ChartDateURLPattern is empty or the date cannot be parsed.
func buildChartDateURL(cfg *config.ListsConfig, dateStr string) (string, error) {
	if cfg.ChartDateURLPattern == "" {
		return "", errors.New("chart_date_url_pattern is not configured for this list")
	}

	t, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return "", fmt.Errorf("invalid date %q: expected YYYY-MM-DD: %w", dateStr, err)
	}

	var dateValue string

	switch cfg.ChartDateFormat {
	case "", "timestamp_ms":
		dateValue = strconv.FormatInt(t.UnixMilli(), 10)
	case "timestamp":
		dateValue = strconv.FormatInt(t.Unix(), 10)
	default:
		dateValue = t.Format(cfg.ChartDateFormat)
	}

	return strings.ReplaceAll(cfg.ChartDateURLPattern, "{date}", dateValue), nil
}

// findCfgpAndListID resolves a list name to its media config and list index,
// scanning entries (one media type's config slice, e.g.
// config.GetSettingsMediaAll().Books) and looking each one up under
// prefix+entries[i].Name. Shared by findSeriesCfgpAndListID,
// findBookCfgpAndListID, findAudiobookCfgpAndListID and
// findMusicCfgpAndListID, which differ only in which media-type slice and
// name prefix they pass in.
func findCfgpAndListID(
	listName, prefix string,
	entries []config.MediaTypeConfig,
) (*config.MediaTypeConfig, int) {
	for entryIndex := range entries {
		cfgp := config.GetSettingsMedia(logger.JoinStrings(prefix, entries[entryIndex].Name))
		if cfgp == nil {
			continue
		}

		if listid, ok := cfgp.ListsMapIdx[listName]; ok {
			return cfgp, listid
		}
	}

	// Lists are matched case-insensitively as a fallback, like the
	// listname comparisons in the database.
	for entryIndex2 := range entries {
		cfgp := config.GetSettingsMedia(logger.JoinStrings(prefix, entries[entryIndex2].Name))
		if cfgp == nil {
			continue
		}

		for listIndex := range cfgp.Lists {
			if strings.EqualFold(cfgp.Lists[listIndex].Name, listName) {
				return cfgp, listIndex
			}
		}
	}

	return nil, -1
}

// mediaEntriesForKind returns the media configs of one kind ("movie",
// "serie", "book", "audiobook", "music").
func mediaEntriesForKind(kind string) []config.MediaTypeConfig {
	allMedia := config.GetSettingsMediaAll()
	if allMedia == nil {
		return nil
	}

	switch kind {
	case "movie":
		return allMedia.Movies
	case "serie":
		return allMedia.Series
	case "book":
		return allMedia.Books
	case "comic":
		return allMedia.Comics
	case "audiobook":
		return allMedia.AudioBooks
	case "music":
		return allMedia.Music
	}

	return nil
}

// notifyManualAdd sends the added_to_db (when dbAdded) and added_to_list
// events of the media config owning listName for a manually added entry.
func notifyManualAdd(kind, listName string, dbid uint, dbAdded bool) {
	cfgp, _ := findCfgpAndListID(listName, logger.JoinStrings(kind, "_"), mediaEntriesForKind(kind))
	if cfgp == nil {
		return
	}

	if dbAdded {
		importfeed.NotifyAdded(cfgp, providers.EventAddedToDB, "", dbid)
	}

	importfeed.NotifyAdded(cfgp, providers.EventAddedToList, listName, dbid)
}

// configuredListName validates a submitted list name against the configured
// lists of one media kind ("movie", "serie", "book", "audiobook") and returns
// the configured spelling. On failure it writes a 400 and returns false.
func configuredListName(c *gin.Context, listName, kind string) (string, bool) {
	if cfgp, listid := findCfgpAndListID(
		listName,
		logger.JoinStrings(kind, "_"),
		mediaEntriesForKind(kind),
	); cfgp != nil &&
		listid >= 0 {
		return cfgp.Lists[listid].Name, true
	}

	c.JSON(
		http.StatusBadRequest,
		gin.H{
			"error": logger.JoinStrings("List '", listName, "' is not configured for ", kind, "s"),
		},
	)

	return "", false
}

// getCSRFToken extracts CSRF token from gin context if available.
func getCSRFToken(c *gin.Context) string {
	if token, exists := c.Get("csrf_token"); exists {
		s, _ := token.(string)
		return s
	}

	return ""
}

// setManualDownloadIndexer resolves the indexer of a manually posted release.
// NZB.Indexer is tagged json:"-" so it can never arrive in the body, yet the
// downloader dereferences it - the client names the indexer config via the
// "indexer" query parameter instead. Writes a 400 and returns false when it is
// missing or unknown.
func setManualDownloadIndexer(c *gin.Context, nzb *apiexternal_v2.Nzbwithprio) bool {
	name := c.Query("indexer")
	if name == "" {
		sendBadRequest(c, "indexer required")

		return false
	}

	indexer := config.GetSettingsIndexer(name)
	if indexer == nil {
		sendBadRequest(c, logger.JoinStrings("indexer ", name, " not found"))

		return false
	}

	nzb.NZB.Indexer = indexer

	return true
}

// jsonValue is v as JSON for a page (a script literal, a data attribute);
// what can't be encoded (a NaN number) is logged and becomes null.
func jsonValue(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		logger.Logtype("warn", 1).Err(err).Msg("JSON for a page")

		return []byte("null")
	}

	return b
}
