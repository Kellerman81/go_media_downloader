package api

import (
	"encoding/json"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Branding: the site's name, icon and own CSS from [general] (brand_name,
// brand_subtitle, brand_icon, brand_css). The icon and the web app manifest
// are served under /brand/, outside /api, so the sign-in page has them.

const defaultIconDir = "/static/img/icons/"

// brandNames are the sidebar's two lines: the name and the subtitle.
func brandNames() (string, string) { return providers.BrandNames() }

// brandFullName is the name with its subtitle ("Go Media Downloader").
func brandFullName() string {
	name, sub := brandNames()
	if sub == "" {
		return name
	}

	return logger.JoinStrings(name, " ", sub)
}

// brandIsOwn reports whether an own name is set.
func brandIsOwn() bool {
	return strings.TrimSpace(config.GetSettingsGeneral().BrandName) != ""
}

// brandIconSetting is the brand_icon setting and whether it is a URL.
func brandIconSetting() (string, bool) {
	icon := strings.TrimSpace(config.GetSettingsGeneral().BrandIcon)

	return icon, strings.HasPrefix(icon, "http://") || strings.HasPrefix(icon, "https://")
}

// brandIconURL is the icon's address; size picks the program's own icon
// file ("48x48", "192x192", ...), an own icon has one size.
func brandIconURL(size string) string {
	icon, isURL := brandIconSetting()

	switch {
	case icon == "":
		return logger.JoinStrings(defaultIconDir+"icon-", size, ".png")
	case isURL:
		return icon
	}

	// The file's time makes a changed icon a new address for the browser.
	v := "0"
	if st, err := os.Stat(icon); err == nil {
		v = strconv.FormatInt(st.ModTime().Unix(), 36)
	}

	return logger.JoinStrings("/brand/icon?v=", v)
}

// brandIconType is the icon's media type for <link> and the manifest.
func brandIconType() string {
	icon, _ := brandIconSetting()
	if icon == "" {
		return "image/png"
	}

	if t := mime.TypeByExtension(
		strings.ToLower(filepath.Ext(strings.SplitN(icon, "?", 2)[0])),
	); t != "" {
		return strings.SplitN(t, ";", 2)[0]
	}

	return "image/png"
}

// styleEndRe finds what would end the <style> element early.
var styleEndRe = regexp.MustCompile(`(?i)</style`)

// brandStyle is the own CSS, after the program's styles.
func brandStyle() gomponents.Node {
	css := strings.TrimSpace(config.GetSettingsGeneral().BrandCSS)
	if css == "" {
		return nil
	}

	return html.StyleEl(
		html.ID("gmd-brand-css"),
		gomponents.Raw(styleEndRe.ReplaceAllString(css, `<\/style`)),
	)
}

// AddBrandRoutes adds the icon, the manifest and /favicon.ico.
func AddBrandRoutes(router *gin.Engine) {
	router.GET("/brand/icon", HandleBrandIcon)
	router.GET("/brand/manifest.webmanifest", HandleBrandManifest)
	router.GET("/favicon.ico", HandleBrandFavicon)
}

// HandleBrandIcon serves an own icon file (/brand/icon).
func HandleBrandIcon(c *gin.Context) {
	icon, isURL := brandIconSetting()

	switch {
	case icon == "":
		c.Redirect(http.StatusFound, defaultIconDir+"icon-192x192.png")
	case isURL:
		c.Redirect(http.StatusFound, icon)
	default:
		if st, err := os.Stat(icon); err != nil || st.IsDir() {
			c.Redirect(http.StatusFound, defaultIconDir+"icon-192x192.png")

			return
		}

		c.Header("Cache-Control", "public, max-age=86400")
		c.File(icon)
	}
}

// HandleBrandFavicon is the browser's /favicon.ico.
func HandleBrandFavicon(c *gin.Context) {
	if icon, _ := brandIconSetting(); icon != "" {
		HandleBrandIcon(c)

		return
	}

	c.File("./static/img/icons/icon-32x32.png")
}

// HandleBrandManifest is the web app manifest with the site's name and
// icon (/brand/manifest.webmanifest).
func HandleBrandManifest(c *gin.Context) {
	m := make(map[string]any)

	if data, err := os.ReadFile("./static/manifest.webmanifest"); err == nil {
		_ = json.Unmarshal(data, &m)
	}

	name, _ := brandNames()

	m["name"], m["short_name"] = brandFullName(), name

	if icon, _ := brandIconSetting(); icon != "" {
		src, typ := brandIconURL(""), brandIconType()

		m["icons"] = []map[string]string{
			{"src": src, "sizes": "any", "type": typ, "purpose": "any"},
			{"src": src, "sizes": "any", "type": typ, "purpose": "maskable"},
		}
	}

	c.Header("Cache-Control", "no-cache")
	c.Header("Content-Type", "application/manifest+json")
	c.JSON(http.StatusOK, m)
}

// validBrandIcon: empty, an http(s) URL or an existing file.
func validBrandIcon(icon string) bool {
	icon = strings.TrimSpace(icon)
	if icon == "" || strings.HasPrefix(icon, "http://") || strings.HasPrefix(icon, "https://") {
		return true
	}

	st, err := os.Stat(icon)

	return err == nil && !st.IsDir()
}
