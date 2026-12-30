package api

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestEqualizerPresets: every preset has a value for each band, within the
// sliders' range, and a name in the panel.
func TestEqualizerPresets(t *testing.T) {
	const bands = 10

	presets := regexp.MustCompile(`(?m)^\t(\w+): \[([-\d, ]+)\]`).FindAllStringSubmatch(playerEqJS, -1)
	if len(presets) < 2 {
		t.Fatal("no presets found")
	}

	for i := range presets {
		name, values := presets[i][1], strings.Split(presets[i][2], ", ")
		if len(values) != bands {
			t.Errorf("%s: %d bands, want %d", name, len(values), bands)
		}

		for j := range values {
			if v, err := strconv.Atoi(values[j]); err != nil || v < -12 || v > 12 {
				t.Errorf("%s: band %d is %q", name, j, values[j])
			}
		}

		if !strings.Contains(playerEqJS, "['"+name+"', _t(") {
			t.Errorf("%s: not in the panel", name)
		}
	}
}
