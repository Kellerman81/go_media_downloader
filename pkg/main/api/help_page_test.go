package api

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// TestHelpSections: the page explains only what the account can do. t()
// marks its texts for the translation of the page; has compares without.
func TestHelpSections(t *testing.T) {
	ids := func(acc *userAccess) (out []string) {
		items := helpSections(acc, "")
		for itemIndex := range items {
			s := items[itemIndex]
			out = append(out, s.id)
		}

		return out
	}

	has := func(acc *userAccess, title string) bool {
		values := helpSections(acc, "")
		for valueIndex := range values {
			s := values[valueIndex]
			if slices.ContainsFunc(
				s.items,
				func(it helpItem) bool { return strings.Trim(it.title, "") == title },
			) {
				return true
			}
		}

		return false
	}

	user := &userAccess{Name: "u", Role: database.RoleUser}
	requester := &userAccess{
		Name:     "r",
		Role:     database.RoleRequestingUser,
		Features: []string{database.FeatureRequest},
	}
	admin := &userAccess{Name: "a", Role: database.RoleAdmin}

	if got := ids(
		user,
	); !slices.Equal(
		got,
		[]string{"help-library", "help-calendar", "help-account", "help-feedback", "help-credits"},
	) {
		t.Errorf("user sections: %v", got)
	}

	titles := []string{
		"Requests",
		"Download",
		"Report a file",
		"Search at the indexers",
		"Search missing",
		"Apps and devices",
	}
	for titleIndex := range titles {
		title := titles[titleIndex]
		if has(user, title) {
			t.Errorf("user is told about %q", title)
		}
	}

	if !slices.Contains(ids(requester), "help-add") || !has(requester, "Requests") ||
		has(requester, "Whole catalogues and manual entries") {
		t.Errorf("requester: %v", ids(requester))
	}

	// Problems: accounts go to their admin, admins to the GitHub project.
	if !has(user, "Contact the admin") || has(user, "Report a problem") ||
		!has(admin, "Report a problem") ||
		has(admin, "Contact the admin") {
		t.Error("feedback items")
	}

	if has(admin, "Requests") || !has(admin, "Whole catalogues and manual entries") ||
		!has(admin, "Download") ||
		!has(admin, "Apps and devices") {
		t.Error("admin items")
	}
}

func TestHelpPage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestData(t)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/help", nil)
	asUser(c, database.RoleUser, "movie_DE")

	HelpPage(c)

	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `href="#help-calendar"`) ||
		!strings.Contains(body, `id="help-account"`) ||
		strings.Contains(body, "help-add") ||
		!strings.Contains(body, `href="/account"`) {
		t.Fatalf("help page: %d %s", w.Code, body)
	}
}

// TestHelpApps: the Apps tab has a card per server that is on and serves
// something of the account's (OPDS without books doesn't), with its
// address, and a table of which server fits which of the account's
// groups; nothing for accounts without the apps feature.
func TestHelpApps(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN"), Music: mediaGroup("Music")})

	g := config.GetSettingsGeneral()
	g.ServeJellyfin, g.ServeWebDAV, g.ServeSubsonic, g.ServeOPDS, g.ServeDLNA = true, true, true, true, false

	apps := &userAccess{
		Name:     "a",
		Role:     database.RoleUser,
		Groups:   []string{"movie_EN", "music_Music"},
		Features: []string{database.FeatureApps},
	}

	s := helpApps(apps, "https://media.example")
	if s == nil {
		t.Fatal("no apps section")
	}

	addresses := map[string]string{}
	svs := s.services
	for svIndex := range svs {
		sv := svs[svIndex]
		addresses[sv.address] = logger.JoinStringsSep(sv.types, ",")
	}

	for a, types := range map[string]string{
		"https://media.example/jellyfin": "movie,album",
		"https://media.example/subsonic": "album",
		"https://media.example/dav":      "movie,album",
	} {
		if addresses[a] != types {
			t.Errorf("%s serves %q, want %q (%v)", a, addresses[a], types, addresses)
		}
	}

	if _, ok := addresses["https://media.example/opds"]; ok {
		t.Error("OPDS card without books or comics")
	}

	var b strings.Builder
	if err := s.body.Render(&b); err != nil {
		t.Fatal(err)
	}

	// Music: Subsonic first (the best fit), then Jellyfin and WebDAV.
	body := b.String()
	if !strings.Contains(
		body,
		`class="btn btn-sm btn-primary me-1 mb-1" href="#help-app-subsonic"`,
	) ||
		!strings.Contains(body, `id="help-app-jellyfin"`) ||
		!strings.Contains(body, ">EN<") {
		t.Errorf("apps tab: %s", body)
	}

	// Every app download has a platform, an icon and a web address; the
	// Jellyfin app links its store pages.
	items := s.services
	for itemIndex := range items {
		sv := items[itemIndex]
		values := sv.apps
		for valueIndex := range values {
			app := values[valueIndex]
			for dIndex := range app.downloads {
				d := &app.downloads[dIndex]

				if !strings.HasPrefix(d[0], "https://") || d[1] == "" || d[2] == "" {
					t.Errorf("%s: download %q", app.title, *d)
				}
			}
		}
	}

	if !strings.Contains(body, `href="https://apps.apple.com/app/id1480192618"`) ||
		!strings.Contains(
			body,
			`href="https://play.google.com/store/apps/details?id=org.jellyfin.mobile"`,
		) ||
		!strings.Contains(body, "fa-brands fa-google-play") {
		t.Error("Jellyfin app store links")
	}

	if helpApps(&userAccess{Name: "u", Role: database.RoleUser}, "https://media.example") != nil {
		t.Error("apps section for an account without the apps feature")
	}
}

// TestHelpPhotosGames: Photos and Games are explained to accounts with
// such groups (a share of a picture group is enough), uploading only to
// accounts that may upload into one.
func TestHelpPhotosGames(t *testing.T) {
	pics, up := t.TempDir(), t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "pics", Path: pics}, {Name: "uploads", Path: up}},
		Media: config.MediaConfig{
			Movies: mediaGroup("EN"),
			Pictures: []config.MediaTypeConfig{{
				Name:       "family",
				Data:       []config.MediaDataConfig{{TemplatePath: "pics"}},
				DataImport: []config.MediaDataImportConfig{{TemplatePath: "uploads"}},
			}},
			Games: []config.MediaTypeConfig{{Name: "Games"}},
		},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	shared := []database.AccountShare{
		{Username: "tiger", MediaGroup: "picture_family", Kind: "folder", Value: pics + "/Urlaub"},
	}

	find := func(acc *userAccess, id, title string) (bool, bool) {
		values := helpSections(acc, "")
		for valueIndex := range values {
			s := values[valueIndex]
			if s.id == id {
				return true, slices.ContainsFunc(
					s.items,
					func(it helpItem) bool { return title != "" && strings.Contains(it.title, title) },
				)
			}
		}

		return false, false
	}

	viewer := &userAccess{Name: "tiger", Role: database.RoleUser, Shares: shared}
	if sec, up := find(viewer, "help-photos", "Uploading pictures"); !sec || up {
		t.Errorf("share without upload: section %v, upload %v", sec, up)
	}

	uploader := &userAccess{
		Name:     "tiger",
		Role:     database.RoleUser,
		Shares:   shared,
		Features: []string{database.FeatureUpload},
	}
	if sec, up := find(uploader, "help-photos", "Uploading pictures"); !sec || !up {
		t.Errorf("share with upload: section %v, upload %v", sec, up)
	}

	// Apps: the WebDAV card has the pictures with the PhotoSync stores.
	g := config.GetSettingsGeneral()
	g.ServeWebDAV = true

	uploader.Features = append(uploader.Features, database.FeatureApps)

	apps := helpApps(uploader, "")
	if apps == nil || !slices.ContainsFunc(apps.services, func(sv helpService) bool {
		return sv.id == "webdav" && slices.ContainsFunc(sv.apps, func(it helpItem) bool {
			return slices.ContainsFunc(
				it.downloads,
				func(d [3]string) bool { return d[0] == "https://apps.apple.com/app/id415850124" },
			) &&
				slices.ContainsFunc(
					it.downloads,
					func(d [3]string) bool { return strings.Contains(d[0], "com.touchbyte.photosync") },
				)
		})
	}) {
		t.Error("no PhotoSync store links for pictures over WebDAV")
	}

	if sec, _ := find(viewer, "help-games", ""); sec {
		t.Error("games without a game group")
	}

	gamer := &userAccess{Name: "g", Role: database.RoleUser, Groups: []string{"game_Games"}}
	if sec, ctl := find(gamer, "help-games", "Controls"); !sec || !ctl {
		t.Errorf("game group: section %v, controls %v", sec, ctl)
	}

	if sec, _ := find(gamer, "help-photos", ""); sec {
		t.Error("photos without a picture group")
	}
}
