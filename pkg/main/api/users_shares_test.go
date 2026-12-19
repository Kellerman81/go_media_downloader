package api

import (
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestValidShare: a share needs a known group, a filter of its kind and a
// valid value; folders must be in the picture group's folders.
func TestValidShare(t *testing.T) {
	root := t.TempDir()
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "pics", Path: root}},
		Media: config.MediaConfig{
			Movies: mediaGroup("EN"),
			Pictures: []config.MediaTypeConfig{
				{Name: "family", Data: []config.MediaDataConfig{{TemplatePath: "pics"}}},
			},
		},
	})

	tcs := []struct {
		group, kind, value, want string
		ok                       bool
	}{
		{"picture_family", "folder", root + "/2025/Urlaub/", root + "/2025/Urlaub", true},
		{"picture_family", "folder", root + "/../etc", "", false},
		{"picture_family", "genre", "Drama", "", false},
		{"movie_EN", "genre", " Animation ", "Animation", true},
		{"movie_EN", "year", "1990-1999", "1990-1999", true},
		{"movie_EN", "year", "nineties", "", false},
		{"movie_EN", "rating", "6,5-", "6,5-", true},
		{"movie_EN", "rating", "great", "", false},
		{"picture_family", "rating", "5-", "", false},
		{"movie_EN", "list", "EN List", "EN List", true},
		{"movie_EN", "list", "Other", "", false},
		{"movie_EN", "folder", "/x", "", false},
		{"movie_XX", "genre", "Drama", "", false},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		got, problem := validShare(tc.group, tc.kind, tc.value)
		if (problem == "") != tc.ok || (tc.ok && got != tc.want) {
			t.Errorf("%s/%s/%q: %q, %q", tc.group, tc.kind, tc.value, got, problem)
		}
	}

	items := []struct {
		v        string
		from, to int
		ok       bool
	}{{"2005", 2005, 2005, true}, {"1990-1999", 1990, 1999, true}, {"2010-", 2010, 0, true}, {"-1980", 0, 1980, true}, {"x", 0, 0, false}, {"-", 0, 0, false}}
	for itemIndex := range items {
		tc := items[itemIndex]
		if from, to, ok := shareYears(
			tc.v,
		); ok != tc.ok ||
			(ok && (from != tc.from || to != tc.to)) {
			t.Errorf("shareYears(%q) = %d, %d, %v", tc.v, from, to, ok)
		}
	}
}
