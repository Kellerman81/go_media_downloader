package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
)

// TestHandleTestParseGame: a game group's name is read as the game scan
// reads it, with the wanted games a release of the name fits.
func TestHandleTestParseGame(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{
		Quality: []config.QualityConfig{{Name: "Games", WantedSystem: []string{"snes"}}},
		Media: config.MediaConfig{
			Movies: mediaGroup("EN"),
			Games:  []config.MediaTypeConfig{{Name: "retro", TemplateQuality: "Games"}},
		},
	})

	if _, err := database.AddGameWanted(
		&database.GameWanted{
			MediaGroup: "retro",
			System:     "snes",
			Title:      "ActRaiser",
			Status:     "wanted",
		},
	); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	form := url.Values{
		"testparse_Filename":   {"ActRaiser.SNES-GoodSet"},
		"testparse_ConfigKey":  {"game_retro"},
		"testparse_QualityKey": {"Games"},
	}
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
	c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	HandleTestParse(c)

	if out := w.Body.String(); !strings.Contains(out, "Fits wanted game:") ||
		!strings.Contains(out, "ActRaiser (") ||
		!strings.Contains(out, "no game of this title") {
		t.Errorf("game parse: %s", out)
	}
}

// TestRenameListAndQuality: a renamed list or quality is saved with
// everything that refers to it; a list of a name another group has too, and
// one of a group with a running job, isn't renamed.
func TestRenameListAndQuality(t *testing.T) {
	gin.SetMode(gin.TestMode)

	movies := append(mediaGroup("EN"), mediaGroup("DE")...)
	movies[0].Data[0].AddFoundList = "EN List"
	movies[0].Lists = append(movies[0].Lists, config.MediaListsConfig{
		Name: "Both", TemplateList: "listA", TemplateQuality: "HD", IgnoreMapLists: []string{"EN List"},
	})
	movies[1].Lists = append(movies[1].Lists, config.MediaListsConfig{Name: "Both", TemplateList: "listA"})
	useTestConfig(t, config.MainConfig{
		Media: config.MediaConfig{Movies: movies, Series: mediaGroup("EN")},
		Export: []config.ExportConfig{{
			Name: "E", Source: "media_lists", SourceLists: []string{"EN List", "DE List"},
			Target: "csv", TargetFile: "/x.csv",
		}},
	})

	for _, q := range []string{
		"insert into dbmovies (id, title) values (1, 'A')",
		"insert into movies (id, dbmovie_id, listname, quality_profile) values (1, 1, 'EN List', 'HD'), (2, 1, 'DE List', 'HD')",
	} {
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	form := func(first, second string) url.Values {
		f := url.Values{}
		for i, name := range []string{"EN", "DE"} {
			row := "media_main_movies_" + strconv.Itoa(i) + "_"
			f.Set(row+"OldName", name)
			f.Set(row+"Name", name)
			f.Set(row+"TemplateQuality", "HD")
			f.Set(row+"TemplateScheduler", "Default")
			f.Set("media_movies_"+strconv.Itoa(i)+"_data_0_TemplatePath", "alpha")

			for j, list := range [][2]string{{name + " List", name + " List"}, {"Both", "Both"}} {
				if i == 0 {
					list[1] = []string{first, second}[j]
				}

				l := "media_movies_" + strconv.Itoa(i) + "_lists_" + strconv.Itoa(j) + "_"
				f.Set(l+"OldName", list[0])
				f.Set(l+"Name", list[1])
				f.Set(l+"TemplateList", "listA")
				f.Set(l+"TemplateQuality", "HD")
			}
		}

		f.Set("media_movies_0_data_0_AddFoundList", "EN List")
		f.Set("media_movies_0_lists_1_IgnoreMapLists", "EN List")
		f.Set("media_main_series_0_OldName", "EN")
		f.Set("media_main_series_0_Name", "EN")
		f.Set("media_main_series_0_TemplateQuality", "HD")
		f.Set("media_main_series_0_TemplateScheduler", "Default")
		f.Set("media_series_0_data_0_TemplatePath", "alpha")
		f.Set("media_series_0_lists_0_Name", "EN List")
		f.Set("media_series_0_lists_0_OldName", "EN List")

		return f
	}

	if out := postConfigForm(t, HandleMediaConfigUpdate, form("EN List", "Mine")); !strings.Contains(
		out, "movie_DE has a list of the same name",
	) {
		t.Errorf("a name two groups use: %s", out)
	}

	const jobID = 4242

	worker.GetGlobalQueueSet().Add(jobID, syncops.Job{ID: jobID, Name: "data_movie_EN", Started: time.Now()})

	out := postConfigForm(t, HandleMediaConfigUpdate, form("Films", "Both"))

	worker.GetGlobalQueueSet().Delete(jobID)

	if !strings.Contains(out, "data_movie_EN is running") {
		t.Errorf("with a running job: %s", out)
	}

	out = postConfigForm(t, HandleMediaConfigUpdate, form("Films", "Both"))
	if !strings.Contains(out, "updated successfully") ||
		!strings.Contains(out, `name="media_movies_0_lists_0_OldName" value="Films"`) {
		t.Errorf("answer: %s", out)
	}

	cfgp := config.GetSettingsMedia("movie_EN")
	if cfgp.Lists[0].Name != "Films" || cfgp.Data[0].AddFoundList != "Films" ||
		cfgp.Lists[1].IgnoreMapLists[0] != "Films" {
		t.Errorf("group: %+v, data %+v", cfgp.Lists, cfgp.Data)
	}

	// The series group still has an "EN List".
	if got := config.GetToml().Export[0].SourceLists; !slices.Equal(got, []string{"Films", "EN List", "DE List"}) {
		t.Errorf("export lists %v", got)
	}

	out = postConfigForm(t, HandleQualityConfigUpdate, url.Values{
		"quality_main_0_OldName": {"HD"}, "quality_main_0_Name": {"High"},
	})
	if !strings.Contains(out, "updated successfully") {
		t.Errorf("answer: %s", out)
	}

	cfgp = config.GetSettingsMedia("movie_EN")
	if cfgp.TemplateQuality != "High" || cfgp.Lists[0].CfgQuality == nil || cfgp.Lists[0].CfgQuality.Name != "High" {
		t.Errorf("quality of the group %q, of the list %+v", cfgp.TemplateQuality, cfgp.Lists[0].CfgQuality)
	}

	if got := database.GetrowsN[string](
		false, 5, "select listname || ' ' || quality_profile from movies order by id",
	); !slices.Equal(got, []string{"Films High", "DE List High"}) {
		t.Errorf("movies: %v", got)
	}

	// The entries name the group's list: one that is named like the [[lists]]
	// entry it uses stays.
	if err := database.ExecNErr("update movies set listname = 'listA' where id = 2"); err != nil {
		t.Fatal(err)
	}

	out = postConfigForm(t, HandleListsConfigUpdate, url.Values{
		"lists_0_OldName": {"listA"}, "lists_0_Name": {"Source"}, "lists_0_ListType": {"imdbcsv"},
	})
	if !strings.Contains(out, "updated successfully") ||
		config.GetSettingsMedia("movie_EN").Lists[0].TemplateList != "Source" {
		t.Errorf("answer: %s, lists %+v", out, config.GetSettingsMedia("movie_EN").Lists)
	}

	if got := database.Getdatarow[string](false, "select listname from movies where id = 2"); got != "listA" {
		t.Errorf("the [[lists]] rename moved the entries to %q", got)
	}
}
