package api

import (
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

type cacheVersion struct {
	key                                 string // form value of the update button
	label, configured, cached, upstream string
	source                              string
	// check finds the newest release (and, for Boxedwine, its web archive).
	check   func(context.Context) (string, string, error)
	install func(ctx context.Context, version, asset string) error
	buildID bool
	err     error
	asset   string
}

func (cd cacheDirs) versions() []cacheVersion {
	scummBuild := ""
	if marker, err := os.ReadFile(filepath.Join(cd.root, "scummvm", "current")); err == nil {
		id := strings.TrimSpace(string(marker))
		if len(id) == 12 {
			if _, err := hex.DecodeString(id); err == nil {
				if cacheVersionFile(filepath.Join(cd.root, "scummvm", id, "scummvm.wasm")) {
					scummBuild = id
				}
			}
		}
	}

	return []cacheVersion{
		{
			key:   "boxedwine",
			label: "Boxedwine", configured: games.BoxedwineActiveVersion(),
			cached: cachedReleases(filepath.Join(cd.root, "boxedwine"), "", ".complete"),
			source: "https://github.com/danoon2/Boxedwine/releases",
			check: func(ctx context.Context) (string, string, error) {
				return latestBrowserRelease(
					ctx,
					"https://api.github.com/repos/danoon2/Boxedwine/releases?per_page=20",
					true,
				)
			},
			install: games.InstallBoxedwine,
		},
		{
			key:        "scummvm",
			label:      "ScummVM",
			configured: t("Rolling browser build"),
			cached:     scummBuild,
			buildID:    true,
			source:     "https://scummvm.kuendig.io/",
			check: func(ctx context.Context) (string, string, error) {
				build, err := games.ScummVMUpstreamBuild(ctx)
				return build, "", err
			},
			install: func(ctx context.Context, _, _ string) error {
				_, err := games.RefreshScummVM(ctx)
				return err
			},
		},
		{
			key:   "jellyfin",
			label: "Jellyfin web client", configured: jfWebVersion(),
			cached: cachedReleases(cd.root, "jellyfin-web-", "index.html"),
			source: "https://github.com/jellyfin/jellyfin/releases/latest",
			check: func(ctx context.Context) (string, string, error) {
				return latestBrowserRelease(
					ctx,
					"https://api.github.com/repos/jellyfin/jellyfin/releases/latest",
					false,
				)
			},
			install: func(ctx context.Context, version, _ string) error {
				return installJellyfinWeb(ctx, strings.TrimPrefix(version, "v"))
			},
		},
		{
			key:   "emulatorjs",
			label: "EmulatorJS", configured: games.EJSActiveVersion(),
			cached: cachedReleases(filepath.Join(cd.root, "emulatorjs"), "", "loader.js"),
			source: "https://github.com/EmulatorJS/EmulatorJS/releases/latest",
			check: func(ctx context.Context) (string, string, error) {
				return latestBrowserRelease(
					ctx,
					"https://api.github.com/repos/EmulatorJS/EmulatorJS/releases/latest",
					false,
				)
			},
			install: func(ctx context.Context, version, _ string) error {
				return games.InstallEJS(ctx, strings.TrimPrefix(version, "v"))
			},
		},
	}
}

// cachedReleases lists versions with the entry file the player needs.
func cachedReleases(parent, prefix, entryFile string) string {
	dirs, _ := os.ReadDir(parent)

	var versions []string

	for directoryIndex := range dirs {
		dir := dirs[directoryIndex]
		version, matches := strings.CutPrefix(dir.Name(), prefix)

		if !dir.IsDir() || !matches {
			continue
		}

		if _, ok := cacheVersionParts(
			version,
		); ok &&
			cacheVersionFile(filepath.Join(parent, dir.Name(), entryFile)) {
			versions = append(versions, version)
		}
	}

	return logger.JoinStringsSep(versions, ", ")
}

func cacheVersionFile(path string) bool {
	st, err := os.Stat(path) //nolint:gosec // path is built from the cache folder listing
	return err == nil && st.Mode().IsRegular()
}

type latestBrowserReleaseReleaseAssets struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

// latestBrowserRelease uses the stable GitHub release. When checking
// Boxedwine it skips releases that lack the browser archive, and returns
// that archive's address too.
func latestBrowserRelease(
	ctx context.Context,
	endpoint string,
	requireWebAsset bool,
) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", "", err
	}

	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "go-media-downloader")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("GitHub: HTTP %d", resp.StatusCode)
	}

	type release struct {
		Tag        string                              `json:"tag_name"`
		Draft      bool                                `json:"draft"`
		Prerelease bool                                `json:"prerelease"`
		Assets     []latestBrowserReleaseReleaseAssets `json:"assets"`
	}

	decoder := json.NewDecoder(io.LimitReader(resp.Body, 1<<20))
	if !requireWebAsset {
		var r release

		if err := decoder.Decode(&r); err != nil {
			return "", "", err
		}

		if r.Tag != "" && !r.Draft && !r.Prerelease {
			return r.Tag, "", nil
		}

		return "", "", errors.New("no stable release reported")
	}

	var releases []release

	if err := decoder.Decode(&releases); err != nil {
		return "", "", err
	}

	items := releases
	for itemIndex := range items {
		r := items[itemIndex]
		if r.Tag == "" || r.Draft || r.Prerelease {
			continue
		}

		// Since 26R2 the release also has the Wine file system alone
		// (TinyCore15Wine11.0-web.zip): Boxedwine's own archive comes first.
		web := ""

		assets := r.Assets
		for assetIndex := range assets {
			asset := &assets[assetIndex]
			name := strings.ToLower(asset.Name)

			if !strings.Contains(name, "web") || !strings.HasSuffix(name, ".zip") {
				continue
			}

			if strings.HasPrefix(name, "boxedwine") {
				return r.Tag, asset.URL, nil
			}

			if web == "" {
				web = asset.URL
			}
		}

		if web != "" {
			return r.Tag, web, nil
		}
	}

	return "", "", errors.New("no stable web archive found in recent releases")
}

func cacheVersionParts(v string) ([3]int, bool) {
	var parts [3]int

	// Boxedwine uses tags such as 26R1.0; the other releases use X.Y.Z.
	v = strings.Replace(strings.TrimPrefix(strings.TrimSpace(v), "v"), "R", ".", 1)

	values := strings.Split(v, ".")

	if len(values) < 2 || len(values) > len(parts) {
		return parts, false
	}

	for valueIndex := range values {
		n, err := strconv.Atoi(values[valueIndex])
		if err != nil || n < 0 {
			return parts, false
		}

		parts[valueIndex] = n
	}

	return parts, true
}

func (v cacheVersion) status() (class, label string) {
	if v.err != nil {
		return "text-bg-warning", t("Version check failed")
	}

	if v.upstream == "" {
		return "", ""
	}

	if v.buildID {
		switch v.cached {
		case "":
			return "text-bg-info", t("Upstream build available")
		case v.upstream:
			return "text-bg-success", t("Up to date")
		default:
			return "text-bg-info", t("Different upstream build available")
		}
	}

	upstream, upOK := cacheVersionParts(v.upstream)
	configured, pinOK := cacheVersionParts(v.configured)

	if !upOK || !pinOK {
		return "text-bg-secondary", t("Version comparison unavailable")
	}

	for upstreamIndex := range upstream {
		switch cmp.Compare(upstream[upstreamIndex], configured[upstreamIndex]) {
		case 1:
			return "text-bg-info", t("Newer release available")
		case -1:
			return "text-bg-secondary", t("Configured release is newer")
		}
	}

	return "text-bg-success", t("Up to date")
}

func renderCacheVersionPanel(cd cacheDirs, csrf string) gomponents.Node {
	return html.Section(html.Class("card mb-3"), hx.Headers(wizardCSRFHeader(csrf)),
		html.Div(
			html.Class("card-body"),
			html.Div(
				html.Class(
					"d-flex flex-wrap gap-2 justify-content-between align-items-center mb-2",
				),
				html.H2(html.Class("h5 mb-0"), gomponents.Text(t("Player versions"))),
				html.Button(
					html.Class("btn btn-sm btn-outline-primary"),
					html.Type("button"),
					hx.Get("/admin/cache/versions"),
					hx.Target("#cacheVersions"),
					gomponents.Attr(
						"hx-disabled-elt",
						"this",
					),
					gomponents.Attr("hx-indicator", "#cacheVersionLoading"),
					html.I(html.Class("fa-solid fa-arrows-rotate me-1")),
					gomponents.Text(t("Check for updates")),
				),
			),
			html.Div(html.ID("cacheVersionLoading"), html.Class("htmx-indicator small text-muted"),
				html.Span(html.Class("spinner-border spinner-border-sm me-1")),
				gomponents.Text(t("Checking versions…")),
			),
			html.Div(
				html.ID("cacheVersions"),
				gomponents.Attr("aria-live", "polite"),
				renderCacheVersions(cd.versions(), ""),
			),
		),
	)
}

// HandleCacheVersions checks upstream only when requested. It never writes
// to the cache or changes the versions in use (HandleCacheVersionUpdate does).
func HandleCacheVersions(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()

	versions := currentCacheDirs().versions()

	var pending sync.WaitGroup

	for versionIndex := range versions {
		pending.Go(func() {
			v := &versions[versionIndex]

			v.upstream, v.asset, v.err = v.check(ctx)
		})
	}

	pending.Wait()

	c.Header("Cache-Control", "no-store")
	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderCacheVersions(versions, "").Render(c.Writer)
}

// HandleCacheVersionUpdate installs the newest release of a player
// (/admin/cache/versions/update: component) and switches to it; the
// release in use stays when the download fails.
func HandleCacheVersionUpdate(c *gin.Context) {
	versions := currentCacheDirs().versions()

	i := slices.IndexFunc(
		versions,
		func(v cacheVersion) bool { return v.key == c.PostForm("component") },
	)
	if i < 0 {
		c.String(http.StatusBadRequest, "unknown component")

		return
	}

	v := &versions[i]

	checkCtx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)

	v.upstream, v.asset, v.err = v.check(checkCtx)

	cancel()

	var alert string

	switch {
	case v.err != nil:
		alert = renderAlert(tf("%s: version check failed: %s", v.label, v.err.Error()), "danger")
	case !v.updatable():
		alert = renderAlert(tf("%s is up to date.", v.label), "info")
	default:
		// Jellyfin's package is some 100 MB; the download goes on if the page is left.
		ctx, cancel := context.WithTimeout(
			context.WithoutCancel(c.Request.Context()),
			30*time.Minute,
		)
		err := v.install(ctx, v.upstream, v.asset)

		cancel()

		if err != nil {
			logger.Logtype("error", 0).
				Err(err).
				Str("component", v.key).
				Str("version", v.upstream).
				Msg("Cache manager: player update failed")

			alert = renderAlert(
				tf(
					"%s: updating to %s failed, the version in use stays: %s",
					v.label,
					v.upstream,
					err.Error(),
				),
				"danger",
			)
		} else {
			logger.Logtype("info", 0).
				Str("component", v.key).
				Str("version", v.upstream).
				Msg("Cache manager: player updated")

			alert = renderAlert(tf("%s updated to %s.", v.label, v.upstream), "success")
		}
	}

	// The table again, with the versions after the update and the check's answer.
	fresh := currentCacheDirs().versions()

	fresh[i].upstream, fresh[i].err = v.upstream, v.err

	c.Header("Cache-Control", "no-store")
	c.Header("Content-Type", "text/html; charset=utf-8")

	_ = renderCacheVersions(fresh, alert).Render(c.Writer)
}

// updatable reports whether the check found a release to update to.
func (v cacheVersion) updatable() bool {
	switch _, label := v.status(); label {
	case t("Newer release available"),
		t("Upstream build available"),
		t("Different upstream build available"):
		return v.install != nil
	}

	return false
}

func renderCacheVersions(versions []cacheVersion, alert string) gomponents.Node {
	rows := make([]gomponents.Node, 0, len(versions))
	for versionIndex := range versions {
		v := versions[versionIndex]
		class, label := v.status()

		var status gomponents.Node

		if label != "" {
			var detail gomponents.Node

			if v.err != nil {
				detail = html.Title(v.err.Error())
			}

			status = html.Span(
				html.Class(logger.JoinStrings("badge ", class)),
				detail,
				gomponents.Text(label),
			)
		}

		rows = append(rows, html.Tr(
			html.Th(html.Scope("row"), gomponents.Text(v.label)),
			html.Td(gomponents.Text(v.configured)),
			html.Td(gomponents.Text(cmp.Or(v.cached, t("Not cached")))),
			html.Td(gomponents.If(v.upstream != "", html.A(
				html.Href(
					v.source,
				),
				html.Target("_blank"),
				html.Rel("noopener"),
				gomponents.Text(v.upstream),
			)), gomponents.If(v.upstream == "", gomponents.Text("–"))),
			html.Td(status),
			html.Td(html.Class("text-end"), gomponents.If(v.updatable(), html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-outline-primary text-nowrap"),
				hx.Post("/admin/cache/versions/update"),
				hx.Vals(string(jsonValue(map[string]string{"component": v.key}))),
				hx.Target("#cacheVersions"),
				gomponents.Attr("hx-disabled-elt", "this"),
				gomponents.Attr("hx-indicator", "#cacheVersionLoading"),
				html.I(html.Class("fa-solid fa-download me-1")),
				gomponents.Text(t("Update")),
			))),
		))
	}

	return html.Div(html.Class("table-responsive"),
		gomponents.If(alert != "", gomponents.Raw(alert)),
		html.Table(html.Class("table table-sm align-middle mb-0"),
			html.THead(html.Tr(
				html.Th(gomponents.Text(t("Component"))),
				html.Th(gomponents.Text(t("Version in use"))),
				html.Th(gomponents.Text(t("Cached version"))),
				html.Th(gomponents.Text(t("Upstream version"))),
				html.Th(gomponents.Text(t("Status"))),
				html.Th(),
			)),
			html.TBody(rows...),
		),
	)
}
