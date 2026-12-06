package api

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestCloneMediaConfig: the wizard's copy of the media section keeps the
// groups of every kind (a new kind must be added to cloneMediaConfig).
func TestCloneMediaConfig(t *testing.T) {
	var live config.MediaConfig

	v := reflect.ValueOf(&live).Elem()
	for i := range v.NumField() {
		v.Field(i).Set(reflect.ValueOf([]config.MediaTypeConfig{{Name: v.Type().Field(i).Name}}))
	}

	out := reflect.ValueOf(cloneMediaConfig(&live))
	for i := range out.NumField() {
		if out.Field(i).Len() != 1 {
			t.Errorf("%s is lost", v.Type().Field(i).Name)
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

	if strings.Count(html, `hx-get="/api/admin/wizard/step/`) != len(wizardStepLabels)-1 ||
		strings.Contains(html, `hx-get="/api/admin/wizard/step/4"`) ||
		!strings.Contains(html, `hx-get="/api/admin/wizard/step/1"`) ||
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
		!strings.Contains(b, `hx-get="/api/admin/wizard/step/1"`) {
		t.Errorf("go-to button: %s", b)
	}
}
