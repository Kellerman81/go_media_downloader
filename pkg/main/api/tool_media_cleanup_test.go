package api

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

func TestCollapseNestedPaths(t *testing.T) {
	got := collapseNestedPaths(
		[]string{"/data/b", "/data", "/data/", "/database", "/other/x", "/other/x/y"},
	)
	want := []string{"/data", "/database", "/other/x"}

	if !slices.Equal(got, want) {
		t.Fatalf("collapseNestedPaths = %v, want %v", got, want)
	}
}

func TestPathWithinAny(t *testing.T) {
	roots := []string{"/data2/movies", "/data/EN_Series"}

	tcs := []struct {
		path string
		want bool
	}{
		{"/data2/movies", true},
		{"/data2/movies/Film (2020)", true},
		{"/data2/movies2", false},
		{"/data2", false},
		{"/data/EN_Series/../DE_Series", false},
		{"/etc", false},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if got := pathWithinAny(cleanPathForTest(tc.path), roots); got != tc.want {
			t.Errorf("pathWithinAny(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func cleanPathForTest(p string) string {
	return collapseNestedPaths([]string{p})[0]
}

// TestCleanupTypes: a type's scan covers its groups' folders only, game
// folders are never walked, images count as media only in picture folders,
// and the broken-links check reads comics, pictures and games.
func TestCleanupTypes(t *testing.T) {
	root := t.TempDir()
	dir := func(name string) string {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}

		return p
	}
	movies, photos, roms, comics := dir("movies"), dir("photos"), dir("roms"), dir("comics")

	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{
			{
				Name: "m",
				Path: movies,
			},
			{Name: "p", Path: photos},
			{Name: "r", Path: roms},
			{Name: "c", Path: comics},
		},
		Media: config.MediaConfig{
			Movies: []config.MediaTypeConfig{
				{Name: "EN", Data: []config.MediaDataConfig{{TemplatePath: "m"}}},
			},
			Pictures: []config.MediaTypeConfig{
				{Name: "Fam", Data: []config.MediaDataConfig{{TemplatePath: "p"}}},
			},
			Games: []config.MediaTypeConfig{
				{Name: "retro", Data: []config.MediaDataConfig{{TemplatePath: "r"}}},
			},
			Comics: []config.MediaTypeConfig{
				{Name: "C", Data: []config.MediaDataConfig{{TemplatePath: "c"}}},
			},
		},
	})

	if got, _ := cleanupScanPaths("", "pictures"); !slices.Equal(got, []string{photos}) {
		t.Errorf("pictures scan: %v", got)
	}

	if got, _ := cleanupScanPaths(
		"",
		"all",
	); slices.Contains(got, roms) ||
		!slices.Contains(got, movies) {
		t.Errorf("all scan: %v", got)
	}

	if got, _ := cleanupScanPaths("", "games"); len(got) != 0 {
		t.Errorf("games scan: %v", got)
	}

	pics := cleanupRoots("pictures")
	if !isMediaFile(filepath.Join(photos, "a.HEIC"), pics) ||
		isMediaFile(filepath.Join(movies, "poster.jpg"), pics) ||
		!isMediaFile(filepath.Join(movies, "m.mkv"), pics) {
		t.Error("image files")
	}

	database.ExecN("insert into comic_files (location) values ('/gone/x.cbz')")
	database.ExecN("insert into pictures (media_group, location) values ('Fam', '/gone/y.jpg')")
	database.ExecN(
		"insert into games (media_group, system, location, title) values ('retro', 'snes', '/gone/z.sfc', 'Z')",
	)

	mts := []string{"comics", "pictures", "games"}
	for mtIndex := range mts {
		mt := mts[mtIndex]
		if n := performBrokenLinksCheck(mt); n != 1 {
			t.Errorf("%s broken links: %d", mt, n)
		}
	}
}
