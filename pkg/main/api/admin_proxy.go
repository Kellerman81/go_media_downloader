// admin_proxy.go lets the session-authenticated admin UI's own
// JavaScript trigger the small set of apikey-gated external API actions it
// needs (starting a search, cancelling a queue item, etc.) without ever
// embedding the real WebAPIKey in a rendered page. Previously wanted.go,
// calendar.go, and the queue page (now queue_page.go) each concatenated
// config.GetSettingsGeneral().WebAPIKey directly into client-side <script>
// blocks - since that key doubles as the login-password fallback (auth.go),
// every page view leaked the effective admin credential into plaintext HTML.

package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// adminProxyRoute pairs an allowlisted path pattern with the HTTP method the
// real external-API route actually requires. The method is decided here,
// server-side, never by the caller - forwarding whatever method the browser
// asked for would let a caller upgrade e.g. a GET into the DELETE that
// /api/queue/cancel/:id actually needs, defeating the point of an allowlist.
type adminProxyRoute struct {
	pattern *regexp.Regexp
	method  string
}

// adminProxyRoutes is a fixed allowlist of external-API path patterns this
// proxy will forward. This is NOT a general-purpose SSRF proxy - only the
// exact actions the admin UI's own JS already needs (see
// wanted.go/calendar_modals.go/queue_page.go) are reachable through it, each
// pinned to the real media types/routes/methods this app actually registers.
var adminProxyRoutes = []adminProxyRoute{
	{regexp.MustCompile(`^/api/movies/search/list/\d+$`), http.MethodGet},
	{regexp.MustCompile(`^/api/series/episodes/search/list/\d+$`), http.MethodGet},
	{regexp.MustCompile(`^/api/series/search/id/\d+$`), http.MethodGet},
	{regexp.MustCompile(`^/api/series/searchrss/seasons/id/\d+$`), http.MethodGet},
	{regexp.MustCompile(`^/api/music/search/list/\d+$`), http.MethodGet},
	{regexp.MustCompile(`^/api/books/search/list/\d+$`), http.MethodGet},
	{regexp.MustCompile(`^/api/comics/search/list/\d+$`), http.MethodGet},
	{regexp.MustCompile(`^/api/audiobooks/search/list/\d+$`), http.MethodGet},
	{regexp.MustCompile(`^/api/queue/cancel/[^/?]+$`), http.MethodDelete},
	{regexp.MustCompile(`^/api/scheduler/(?:stop|start|queue)/\d+$`), http.MethodPost},
	{
		regexp.MustCompile(`^/api/(?:books|comics|audiobooks|music)/search/missing/[^/?]+$`),
		http.MethodGet,
	},
	{
		regexp.MustCompile(
			`^/api/(?:movies|series|books|comics|audiobooks|music)/search/[^/?]+/missing/[^/?]+$`,
		),
		http.MethodGet,
	},
	{regexp.MustCompile(`^/api/music/discover/series/artist/\d+$`), http.MethodGet},
	{
		regexp.MustCompile(`^/api/(?:movies|series|music|audiobooks|books|comics)/refresh/\d+$`),
		http.MethodGet,
	},
}

// adminProxyClient is the client of the self-loopback call; the timeout
// comes from adminProxyTimeout per request.
var adminProxyClient = &http.Client{}

// adminProxyTimeout bounds a proxied call. A search asks every indexer of
// the quality and waits for them (each up to its own timeout), which takes
// minutes; with 30 s the admin's search stopped with "proxied request
// failed" while it was still running. Everything else answers at once, so
// a hang there means the app deadlocking on itself.
func adminProxyTimeout(path string) time.Duration {
	if strings.Contains(path, "/search") {
		return 10 * time.Minute
	}

	return 30 * time.Second
}

// resolveProxyMethod returns the required HTTP method for path (no query
// string) and whether it's allowed through this proxy at all.
func resolveProxyMethod(path string) (string, bool) {
	items := adminProxyRoutes
	for itemIndex := range items {
		r := items[itemIndex]
		if r.pattern.MatchString(path) {
			return r.method, true
		}
	}

	return "", false
}

// HandleAdminAPIProxy forwards an allowlisted external-API request to this
// same process's own listener, attaching the real WebAPIKey server-side.
// The caller (already authenticated via the admin session + CSRF, per
// protectAdminRoutes) never needs to know the real key.
func HandleAdminAPIProxy(c *gin.Context) {
	target := c.Query("path")
	if target == "" {
		sendBadRequest(c, "path query parameter is required")

		return
	}

	u, err := url.Parse(target)
	if err != nil || u.IsAbs() || u.Host != "" {
		sendBadRequest(c, "path must be a relative in-app API path")

		return
	}

	method, ok := resolveProxyMethod(u.Path)
	if !ok {
		sendForbidden(c, "path is not allowed through this proxy")

		return
	}

	if acc := accessOf(c); !acc.Admin() && !acc.allowsProxyPath(u.Path) {
		sendForbidden(c, "not allowed for this account")

		return
	}

	q := u.Query()
	q.Set(StrApikey, config.GetSettingsGeneral().WebAPIKey)

	u.RawQuery = q.Encode()

	target = logger.JoinStrings(
		"http://127.0.0.1:",
		config.GetSettingsGeneral().WebPort,
		u.String(),
	)

	ctx, cancel := context.WithTimeout(c.Request.Context(), adminProxyTimeout(u.Path))
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		sendBadRequest(c, "failed to build proxied request")

		return
	}

	resp, err := adminProxyClient.Do(req)
	if err != nil {
		// *url.Error embeds the full target URL including the apikey we
		// appended, so log only the inner error and the bare path.
		logErr := err

		if uerr, ok := errors.AsType[*url.Error](err); ok {
			logErr = uerr.Err
		}

		logger.Logtype("error", 0).Err(logErr).Str("path", u.Path).Msg("admin proxy request failed")
		sendBadRequest(c, "proxied request failed")

		return
	}
	defer resp.Body.Close()

	if ct := resp.Header.Get("Content-Type"); ct != "" {
		c.Header("Content-Type", ct)
	}

	c.Status(resp.StatusCode)
	io.Copy(c.Writer, resp.Body)
}
