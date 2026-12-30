package api

import (
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestQualityTypeField: a quality's type is a select of all five types,
// the music audio formats (5) included, and the table filter offers them too.
func TestQualityTypeField(t *testing.T) {
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	out := renderComponentToString(renderTableEditForm("qualities",
		map[string]any{"id": 1, "type": int64(5), "name": "FLAC"}, "1", "x"))

	if !strings.Contains(
		out,
		`<option value="5" selected>Audio format (music, audiobooks)</option>`,
	) ||
		!strings.Contains(out, `<option value="1">Resolution</option>`) {
		t.Errorf("form: %s", out)
	}

	if v := qualityTypeFilter(true); len(v) != 6 || v[5] != "5" {
		t.Errorf("filter values: %v", v)
	}
}

func TestDatabaseSeriesReferenceFields(t *testing.T) {
	accessTestData(t)
	data := map[string]any{"dbserie_id": 1, "listname": "X List"}
	add := renderComponentToString(adminAddModal("series", "test-token"))
	edit := renderComponentToString(renderTableEditForm("series", data, "1", "test-token"))
	url := `data-ajax-url="/admin/dropdown/dbseries/dbserie_id"`
	forms := []struct{ html, id string }{
		{add, "db-table-form-series-new-field-dbserie_id"},
		{edit, "db-table-form-series-1-field-dbserie_id"},
	}
	for formIndex := range forms {
		form := forms[formIndex]
		wants := []string{
			url,
			`name="field-dbserie_id"`,
			`id="` + form.id + `"`,
			`for="` + form.id + `"`,
		}
		for wantIndex := range wants {
			want := wants[wantIndex]
			if !strings.Contains(form.html, want) {
				t.Errorf("missing %s from %s", want, form.id)
			}
		}
	}
	if !strings.Contains(edit, `<option value="1" selected>Show</option>`) {
		t.Errorf("edit form did not preserve the current series: %s", edit)
	}

	unmatched := renderComponentToString(
		renderTableEditForm("series", map[string]any{"dbserie_id": 10101}, "1", "test-token"),
	)
	if !strings.Contains(unmatched, `<option value="10101" selected>10101</option>`) {
		t.Errorf("edit form lost an unmatched reference: %s", unmatched)
	}

	history := renderComponentToString(
		renderTableEditForm(
			"movie_histories",
			map[string]any{"download_id": "abc"},
			"1",
			"test-token",
		),
	)
	if strings.Contains(history, "choices-ajax") ||
		!strings.Contains(history, `name="field-download_id"`) {
		t.Errorf("an external download ID was not rendered as a normal field: %s", history)
	}
}
