package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestBackupFiles: the files of the backup folder, newest first; only their
// names can be downloaded.
func TestBackupFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "backup")

	if err := os.MkdirAll(filepath.Join(dir, "databases"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	nameList := []string{
		"config.toml.20261101_120000",
		"data.db.53.20261128_080000",
		".cfgwrite-1.tmp",
	}
	for elementIndex := range nameList {
		p := filepath.Join(dir, nameList[elementIndex])
		if err := os.WriteFile(p, []byte(nameList[elementIndex]), 0o600); err != nil {
			t.Fatal(err)
		}

		mod := now.Add(time.Duration(elementIndex) * time.Hour)
		if err := os.Chtimes(p, mod, mod); err != nil {
			t.Fatal(err)
		}
	}

	files, err := listBackups(dir)
	if err != nil {
		t.Fatal(err)
	}

	if len(files) != 2 || files[0].name != "data.db.53.20261128_080000" ||
		files[0].kind != "Database" ||
		files[1].kind != "Configuration" {
		t.Fatalf("files %+v", files)
	}

	for name, ok := range map[string]bool{
		"data.db.53.20261128_080000": true,
		"../secret":                  false,
		"databases":                  false,
		".cfgwrite-1.tmp":            false,
		"":                           false,
		"missing":                    false,
	} {
		if got := backupPath(dir, name) != ""; got != ok {
			t.Errorf("%q: %v, want %v", name, got, ok)
		}
	}
}
