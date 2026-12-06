package api

import (
	"net/http"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/gin-gonic/gin"
)

// webPortalPrefixes are the web interface's paths: the pages, their static
// files and share links. The REST API (/api/movies, /api/queue, ...), the
// app endpoints (/jellyfin, /subsonic, /dav, /opds, /dlna) and /swagger
// are not.
var webPortalPrefixes = []string{
	"/api/admin", "/api/manage", "/api/login", "/api/logout", "/api/static",
	"/api/share", "/api/cast", "/api/castcover", "/static",
}

// isWebPortalPath reports whether a request path belongs to the web
// interface.
func isWebPortalPath(path string) bool {
	switch path {
	case "/", "/api", "/api/", "/sw.js":
		return true
	}

	for _, p := range webPortalPrefixes {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}

	return false
}

// WebPortalGate turns the web interface away while web_portal_enabled is
// false (read per request, so a changed config applies at once).
func WebPortalGate(c *gin.Context) {
	g := config.GetSettingsGeneral()
	if g == nil || g.WebPortalEnabled || !isWebPortalPath(c.Request.URL.Path) {
		c.Next()

		return
	}

	c.String(http.StatusForbidden,
		"The web interface is disabled: set web_portal_enabled = true in [general] of config.toml.")
	c.Abort()
}
