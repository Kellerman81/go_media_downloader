package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/gin-gonic/gin"
)

// TestCloneMediaConfig: the wizard's copy of the media section keeps the
// groups of every kind (a new kind must be added to cloneMediaConfig).
func TestCloneMediaConfig(t *testing.T) {
	var live config.MediaConfig

	v := reflect.ValueOf(&live).Elem()
	for numFieldIndex := range v.NumField() {
		v.Field(numFieldIndex).
			Set(reflect.ValueOf([]config.MediaTypeConfig{{Name: v.Type().Field(numFieldIndex).Name}}))
	}

	out := reflect.ValueOf(cloneMediaConfig(&live))
	for numFieldIndex2 := range out.NumField() {
		if out.Field(numFieldIndex2).Len() != 1 {
			t.Errorf("%s is lost", v.Type().Field(numFieldIndex2).Name)
		}
	}

	live.Comics[0].Name = "changed"
	if reflect.ValueOf(cloneMediaConfig(&live)).
		FieldByName("Comics").
		Index(0).
		FieldByName("Name").
		String() !=
		"changed" ||
		out.FieldByName("Comics").Index(0).FieldByName("Name").String() != "Comics" {
		t.Error("not a copy")
	}
}

// TestWizardProgressBarLinks: every step but the current one leads there
// with the choices so far.
func TestWizardProgressBarLinks(t *testing.T) {
	html := renderComponentToString(wizardProgressBar(wizStepServices))

	if strings.Count(html, `hx-get="/admin/wizard/step/`) != len(wizardStepLabels)-1 ||
		strings.Contains(html, `hx-get="/admin/wizard/step/4"`) ||
		!strings.Contains(html, `hx-get="/admin/wizard/step/1"`) ||
		strings.Count(html, `hx-include="#wizardCarry"`) != len(wizardStepLabels)-1 ||
		!strings.Contains(html, `aria-current="step"`) {
		t.Errorf("progress bar: %s", html)
	}

	if b := renderComponentToString(
		wizardGoToButton(wizStepGroups),
	); !strings.Contains(
		b,
		"Go to step 1: Media Groups",
	) ||
		!strings.Contains(b, `hx-get="/admin/wizard/step/1"`) {
		t.Errorf("go-to button: %s", b)
	}
}

// TestWizardFinalizePicturesGames: a picture group gets only its folder, a
// game group its folders and a quality profile with the game categories,
// neither a regex or schedule; the review shows both.
func TestWizardFinalizePicturesGames(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})
	t.Chdir(t.TempDir()) // the config backup goes to ./backup

	state := wizardState{Groups: map[string]wizardGroupState{
		"pictures": {Enabled: true, Name: "Photos", LibraryPath: "alpha", ImportPath: "alpha"},
		"games":    {Enabled: true, Name: "Arcade", LibraryPath: "alpha", ImportPath: "alpha"},
	}}
	form := url.Values{"wizard_rec_games_shown": {"1"}, "wizard_rec_games_dlcat": {"Roms"}}
	ctx := func() *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		return c
	}

	plan, alert := wizardPlanFinalize(ctx(), state)
	if len(plan) != 2 {
		t.Fatalf("plan: %d %s", len(plan), alert)
	}

	review := renderComponentToString(renderWizardReview(plan, "tok"))
	if !strings.Contains(review, "Picture folder") || !strings.Contains(review, "Arcade-Quality") {
		t.Errorf("review: %s", review)
	}

	if msg := wizardSaveFinalizeStep(ctx(), state); !strings.Contains(msg, "saved") {
		t.Fatalf("save: %s", msg)
	}

	media := config.GetSettingsMediaAll()
	if len(media.Pictures) != 1 || len(media.Pictures[0].Data) != 1 ||
		len(media.Pictures[0].DataImport) != 0 || media.Pictures[0].TemplateQuality != "" {
		t.Errorf("picture group: %+v", media.Pictures)
	}

	if len(media.Games) != 1 || media.Games[0].TemplateQuality != "Arcade-Quality" ||
		len(media.Games[0].DataImport) != 1 || len(media.Games[0].Lists) != 0 {
		t.Errorf("game group: %+v", media.Games)
	}

	q, ok := config.GetSettingsQualityOk("Arcade-Quality")
	if !ok || len(q.Indexer) != 1 || q.Indexer[0].CategoriesIndexer != "1000,4000" ||
		q.Indexer[0].CategoryDownloader != "Roms" || q.Indexer[0].TemplateRegex != "" {
		t.Errorf("game quality: %+v", q)
	}

	if _, ok := config.GetSettingsQualityOk("Photos-Quality"); ok {
		t.Error("a quality profile for the picture group")
	}

	items := config.GetSettingsRegexAll()
	for itemIndex := range items {
		r := items[itemIndex]
		if r.Name == "Arcade-Regex" || r.Name == "Photos-Regex" {
			t.Errorf("regex %s", r.Name)
		}
	}

	values := config.GetSettingsSchedulerAll()
	for valueIndex := range values {
		s := values[valueIndex]
		if s.Name == "Arcade-Schedule" || s.Name == "Photos-Schedule" {
			t.Errorf("schedule %s", s.Name)
		}
	}

	// A second run with the same names would overwrite them.
	if _, alert := wizardPlanFinalize(ctx(), state); !strings.Contains(alert, "Arcade") ||
		!strings.Contains(alert, "Photos") {
		t.Errorf("conflicts: %s", alert)
	}
}
