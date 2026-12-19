package api

import (
	"strings"
	"testing"
)

// TestPlayerWizardButton: the two player fields get the wizard, other
// array fields don't.
func TestPlayerWizardButton(t *testing.T) {
	cases := []struct {
		name, typ string
		value     any
		want      string
	}{
		{
			"PlayerVideoProfiles",
			"array",
			[]string{"1080p|1080|8000|192"},
			"gmdPlayerWizard(&#39;video",
		},
		{"PlayerAudioBitrates", "arrayint", []int{320, 128}, "gmdPlayerWizard(&#39;audio"},
		{"MediaServerPathMap", "array", []string{"/a=/b"}, ""},
	}

	for testCaseIndex := range cases {
		tc := cases[testCaseIndex]
		s := renderComponentToString(
			renderFormGroup("general", nil, nil, tc.name, tc.typ, tc.value, nil),
		)
		if tc.want != "" && !strings.Contains(s, tc.want) {
			t.Errorf("%s without wizard", tc.name)
		}

		if tc.want == "" && strings.Contains(s, "gmdPlayerWizard") {
			t.Errorf("%s with wizard", tc.name)
		}
	}
}
