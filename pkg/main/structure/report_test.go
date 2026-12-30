package structure

import (
	"context"
	"testing"
)

// TestImportWatch: the folders of WithImportWatch and those below them are
// watched (taken although new, reported), others not.
func TestImportWatch(t *testing.T) {
	var got []ImportResult

	ctx := WithImportWatch(
		context.Background(),
		[]string{"/imp/Movie (2026)/", ""},
		func(r ImportResult) { got = append(got, r) },
	)

	for path, want := range map[string]bool{
		"/imp/Movie (2026)":               true,
		"/imp/Movie (2026)/Movie.mkv":     true,
		"/imp/Movie (2026)/sub/Movie.mkv": true,
		"/imp/Movie (2026) 2/Movie.mkv":   false,
		"/imp/Other/Movie.mkv":            false,
		"/imp":                            false,
	} {
		if _, ok := watched(ctx, path); ok != want {
			t.Errorf("%s: watched %v", path, ok)
		}
	}

	reportImport(
		ctx,
		ImportResult{File: "/imp/Movie (2026)/Movie.mkv", Target: "/lib/Movie (2026)"},
	)
	reportImport(ctx, ImportResult{File: "/imp/Other/Movie.mkv", Target: "/lib/Other"})

	if len(got) != 1 || got[0].Target != "/lib/Movie (2026)" {
		t.Errorf("reported %+v", got)
	}

	if _, ok := watched(context.Background(), "/imp/Movie (2026)"); ok {
		t.Error("watched without WithImportWatch")
	}

	reportImport(context.Background(), ImportResult{File: "/x"})
}
