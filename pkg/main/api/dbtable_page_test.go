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
