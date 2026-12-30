package api

import (
	"net/http"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// userPagePrefixes are the pages every account may open (each checks the
// account's rights); the admin pages are below /admin.
var userPagePrefixes = []string{
	"/library",
	"/photos",
	"/games",
	"/calendar",
	"/help",
	"/account",
	"/metadata-search",
	"/search",
	"/add",
}

// webPortalPrefixes are the web interface's paths: the pages, their static
// files and share links. The REST API (/api/movies, /api/queue, ...), the
// app endpoints (/jellyfin, /subsonic, /dav, /opds, /dlna) and /swagger
// are not.
var webPortalPrefixes = append([]string{
	"/admin",
	"/login",
	"/logout",
	"/share",
	"/gallery",
	"/party",
	"/public",
	"/cast",
	"/castcover",
	"/static",
}, userPagePrefixes...)

func hasPathPrefix(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, logger.JoinStrings(prefix, "/"))
}

// isWebPortalPath reports whether a request path belongs to the web
// interface.
func isWebPortalPath(path string) bool {
	if path == "/" || path == "/sw.js" {
		return true
	}

	return slices.ContainsFunc(
		webPortalPrefixes,
		func(p string) bool { return hasPathPrefix(path, p) },
	)
}

// movedPagePath is the path of a link stored before the pages moved out of
// /api (2026-12): /api/admin/library -> /library, /api/admin/... ->
// /admin/...; other paths stay.
func movedPagePath(path string) string {
	rest, ok := strings.CutPrefix(path, "/api/admin")
	if !ok || (rest != "" && !strings.ContainsAny(rest[:1], "/?#")) {
		return path
	}

	if slices.ContainsFunc(userPagePrefixes, func(p string) bool {
		return rest == p ||
			strings.HasPrefix(rest, p) && strings.ContainsAny(rest[len(p):len(p)+1], "/?#")
	}) {
		return rest
	}

	return logger.JoinStrings("/admin", rest)
}

// oldWebPath is the current path of a web address from before the pages
// left /api (/api/admin/library, /api/share/<token>, /api/login, ...);
// "" when path isn't one.
func oldWebPath(path string) string {
	if path == "/api" || path == "/api/" {
		return "/"
	}

	if moved := movedPagePath(path); moved != path {
		return moved
	}

	rest, ok := strings.CutPrefix(path, "/api")
	if !ok || rest == "" || rest[0] != '/' || !isWebPortalPath(rest) {
		return ""
	}

	return rest
}

// redirectOldWebPath sends a request for an old web address to its new
// one, keeping the query: 301 for GET and HEAD, 308 (method and body kept)
// for the rest. False when the path isn't an old web address.
func redirectOldWebPath(c *gin.Context) bool {
	to := oldWebPath(c.Request.URL.Path)
	if to == "" {
		return false
	}

	if q := c.Request.URL.RawQuery; q != "" {
		to = logger.JoinStrings(to, "?", q)
	}

	code := http.StatusMovedPermanently
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		code = http.StatusPermanentRedirect
	}

	c.Redirect(code, to)

	return true
}

// needsLogin reports whether a path is behind the login: the admin pages
// and the pages of every account.
func needsLogin(path string) bool {
	return hasPathPrefix(path, "/admin") ||
		slices.ContainsFunc(userPagePrefixes, func(p string) bool { return hasPathPrefix(path, p) })
}

// WebPortalGate turns the web interface away while web_portal_enabled is
// false. The setting is read per request, but a hand edit of config.toml
// reaches it only through the file watcher (enable_file_watcher) or a restart.
func WebPortalGate(c *gin.Context) {
	g := config.GetSettingsGeneral()
	if g == nil || g.WebPortalEnabled || !isWebPortalPath(c.Request.URL.Path) {
		c.Next()

		return
	}

	msg := "The web interface is disabled: set web_portal_enabled = true in [general] of config.toml, then restart the program."
	if config.FileWatcherActive.Load() {
		msg = "The web interface is disabled: set web_portal_enabled = true in [general] of config.toml; the change applies when the file is saved."
	}

	c.String(http.StatusForbidden, msg)
	c.Abort()
}
