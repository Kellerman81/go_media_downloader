package structure

import (
	"context"
	"path/filepath"
	"strings"
)

// ImportResult is what the import did with a file: moved to Target, or
// not imported (Err; Deleted when the import removed the file).
type ImportResult struct {
	Err     error
	File    string
	Target  string // the folder the file went to
	Reason  string // why it wasn't imported: wrong_language, no_match, ...
	Deleted bool
}

type importWatch struct {
	report  func(ImportResult)
	folders []string
}

type importWatchKey struct{}

// WithImportWatch makes the import of folders (and the folders below them)
// take them although their files are new (a download that has just
// finished, not one still being written) and report what it did with each
// of their files to report.
func WithImportWatch(
	ctx context.Context,
	folders []string,
	report func(ImportResult),
) context.Context {
	cleaned := make([]string, 0, len(folders))
	for i := range folders {
		if folders[i] != "" {
			cleaned = append(cleaned, filepath.Clean(folders[i]))
		}
	}

	return context.WithValue(ctx, importWatchKey{}, &importWatch{folders: cleaned, report: report})
}

// watched reports whether path is (in) a folder of WithImportWatch.
func watched(ctx context.Context, path string) (*importWatch, bool) {
	w, _ := ctx.Value(importWatchKey{}).(*importWatch)
	if w == nil {
		return nil, false
	}

	path = filepath.Clean(path)
	for i := range w.folders {
		if path == w.folders[i] ||
			strings.HasPrefix(path, w.folders[i]+string(filepath.Separator)) {
			return w, true
		}
	}

	return nil, false
}

func reportImport(ctx context.Context, r ImportResult) {
	if w, ok := watched(ctx, r.File); ok && w.report != nil {
		w.report(r)
	}
}
