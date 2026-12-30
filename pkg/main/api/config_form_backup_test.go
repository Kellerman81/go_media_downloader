package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

func postConfigForm(t *testing.T, h gin.HandlerFunc, form url.Values) string {
	t.Helper()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h(c)

	return w.Body.String()
}

func backupRecords(t *testing.T) string {
	t.Helper()

	return strings.Join(database.GetrowsN[string](
		false, 100,
		"select target || ' ' || media_group || ' ' || location from backup_files order by target, location",
	), "; ") + " | " + strings.Join(database.GetrowsN[string](
		false, 100, "select name || ' ' || substr(since, 1, 4) from backup_targets order by name",
	), "; ")
}

// TestRenameBackup: a renamed target and a renamed group take their backup
// records along, also when two targets swap names, and the page learns the
// new names.
func TestRenameBackup(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Books: mediaGroup("EN"), Pictures: mediaGroup("EN")},
		Backup: []config.BackupTargetConfig{
			{Name: "new0", Remote: "a:", MediaGroups: []string{"movie_EN", "book_EN"}},
			{Name: "b", Remote: "b:", MediaGroups: []string{"book_EN"}},
		},
		Sites: []config.SiteConfig{
			{Name: "Tube", SearchURL: "https://x.test/?q={query}", MediaType: "movie", MediaGroup: "EN"},
		},
	})

	for _, q := range []string{
		"insert into backup_targets (name, since) values ('new0', '2020-01-01 00:00:00'), ('b', '2021-01-01 00:00:00'), ('Drive', '2019-01-01 00:00:00')",
		`insert into backup_files (target, media_group, location, removed_at) values
		('new0', 'movie_EN', '/1', null), ('new0', 'book_EN', '/2', null), ('b', 'book_EN', '/1', null),
		('Drive', 'book_EN', '/1', '2019-02-01 00:00:00'), ('Drive', 'book_EN', '/3', null),
		('Drive', 'book_EN', '/4', '2019-02-01 00:00:00')`,
	} {
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	target := func(i, old, name string) url.Values {
		return url.Values{
			"backup_" + i + "_OldName":     {old},
			"backup_" + i + "_Name":        {name},
			"backup_" + i + "_Remote":      {name + ":"},
			"backup_" + i + "_MediaGroups": {"movie_EN", "book_EN"},
		}
	}
	form := func(vs ...url.Values) url.Values {
		out := url.Values{}
		for i := range vs {
			for k, v := range vs[i] {
				out[k] = v
			}
		}

		return out
	}
	want := func(step, records string) {
		t.Helper()

		if got := backupRecords(t); got != records {
			t.Errorf("%s:\n got %s\nwant %s", step, got, records)
		}
	}

	// The leftovers of an earlier "Drive" go, but for the file only it has.
	out := postConfigForm(t, HandleBackupConfigUpdate,
		form(target("0", "new0", "Drive"), target("1", "b", "b"), target("2", "new2", "c")))
	if !strings.Contains(out, "updated successfully") ||
		!strings.Contains(out, `name="backup_0_OldName" value="Drive" hx-swap-oob="true"`) {
		t.Errorf("answer: %s", out)
	}

	want("renamed", "Drive movie_EN /1; Drive book_EN /2; Drive book_EN /4; b book_EN /1 | Drive 2020; b 2021")

	postConfigForm(t, HandleBackupConfigUpdate,
		form(target("0", "Drive", "b"), target("1", "b", "Drive")))
	want("swapped", "Drive book_EN /1; b movie_EN /1; b book_EN /2; b book_EN /4 | Drive 2021; b 2020")

	// A removed target and a new one are no rename.
	postConfigForm(t, HandleBackupConfigUpdate,
		form(target("0", "b", "b"), target("2", "", "x")))
	want("removed", "Drive book_EN /1; b movie_EN /1; b book_EN /2; b book_EN /4 | Drive 2021; b 2020")

	group := func(kind, old, name string) url.Values {
		row := "media_main_" + kind + "_0_"

		return url.Values{
			row + "OldName": {old}, row + "Name": {name},
			row + "TemplateQuality": {"HD"}, row + "TemplateScheduler": {"Default"},
			"media_" + kind + "_0_data_0_TemplatePath": {"alpha"},
		}
	}

	out = postConfigForm(t, HandleMediaConfigUpdate,
		form(group("movies", "EN", "EN"), group("books", "EN", "Ebooks"), group("pictures", "EN", "EN")))
	if !strings.Contains(out, "updated successfully") ||
		!strings.Contains(out, `name="media_main_books_0_OldName" value="Ebooks"`) {
		t.Errorf("answer: %s", out)
	}

	// A renamed movie group: its site and downloads follow, not those of a
	// series group of the same name.
	for _, q := range []string{
		"insert into site_downloads (site, media_type, media_group) values ('Tube', 'movie', 'EN'), ('Tube', 'series', 'EN'), ('Tube', 'movie', 'DE')",
	} {
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	out = postConfigForm(t, HandleMediaConfigUpdate,
		form(group("movies", "EN", "my_films"), group("books", "Ebooks", "Ebooks"), group("pictures", "EN", "EN")))
	if !strings.Contains(out, "updated successfully") {
		t.Errorf("answer: %s", out)
	}

	if g := strings.Join(database.GetrowsN[string](
		false, 10, "select media_type || '_' || media_group from site_downloads order by id",
	), " "); g != "movie_my_films series_EN movie_DE" {
		t.Errorf("groups of the site downloads: %s", g)
	}

	if g := config.GetSettingsSiteAll()[0].MediaGroup; g != "my_films" {
		t.Errorf("group of the site: %s", g)
	}

	// Pictures too, with the sessions and exports.
	if err := database.ExecNErr(
		"insert into pictures (media_group, location, folder, file_size, file_mtime) values ('EN', '/a.jpg', '', 1, 1)",
	); err != nil {
		t.Fatal(err)
	}

	sess := sessionStore.createSession(
		&userAccess{Name: "anna", Role: database.RoleUser, Groups: []string{"picture_EN", "movie_my_films"}}, "",
	)
	defer sessionStore.deleteSession(sess.ID)

	if err := config.UpdateCfgEntryAny([]config.ExportConfig{
		{Name: "x", MediaType: "movie", Source: "database", Target: "csv", TargetFile: "/tmp/x.csv", SourceGroups: []string{"movie_my_films"}},
	}); err != nil {
		t.Fatal(err)
	}

	postConfigForm(t, HandleMediaConfigUpdate, form(
		group("movies", "my_films", "films"), group("books", "Ebooks", "Ebooks"), group("pictures", "EN", "Family"),
	))

	if g := database.Getdatarow[string](false, "select media_group from pictures"); g != "Family" {
		t.Errorf("group of the picture: %s", g)
	}

	if s, _ := sessionStore.getSession(sess.ID); strings.Join(s.Groups, " ") != "picture_Family movie_films" {
		t.Errorf("groups of the session: %v", s.Groups)
	}

	if g := config.GetSettingsExportAll()[0].SourceGroups[0]; g != "movie_films" {
		t.Errorf("group of the export: %s", g)
	}

	site := config.SiteConfig{MediaType: "movie", MediaGroup: "EN"}
	if siteDownloadGroup(1, &site); site.MediaGroup != "films" {
		t.Errorf("a running download has the group %s", site.MediaGroup)
	}

	want("group", "Drive book_Ebooks /1; b movie_films /1; b book_Ebooks /2; b book_Ebooks /4 | Drive 2021; b 2020")

	if g := strings.Join(config.GetSettingsBackupAll()[0].MediaGroups, " "); g != "movie_films book_Ebooks" {
		t.Errorf("groups of the target: %s", g)
	}
}
