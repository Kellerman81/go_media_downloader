package structure

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

func TestIsArchiveFile(t *testing.T) {
	for in, want := range map[string]bool{
		"movie.rar": true, "MOVIE.ZIP": true, "a.tar.gz": true, "a.tgz": true, "a.7z": true,
		"a.xz": true, "movie.mkv": false, "a.r00": false, "rar": false,
	} {
		if got := IsArchiveFile(in); got != want {
			t.Errorf("IsArchiveFile(%q) = %t, want %t", in, got, want)
		}
	}
}

func TestIsMainArchiveFile(t *testing.T) {
	for in, want := range map[string]bool{
		"movie.rar":         true,
		"movie.part1.rar":   true,
		"movie.part01.rar":  true,
		"movie.PART001.RAR": true,
		"movie.part2.rar":   false,
		"movie.part02.rar":  false,
		"movie.zip":         true,
		"movie.7z":          true,
		"movie.7z.001":      true,
		"movie.7z.002":      false,
		"movie.001":         true,
		"movie.002":         false,
		"movie.r00":         false,
		"movie.mkv":         false,
		"movie.tar.gz":      true,
		// ".Part" in the title is not a volume number.
		"Dune.Part.Two.2024.2160p.rar":                true,
		"Harry.Potter.Hallows.Part.1.2010.1080p.rar":  true,
		"Harry.Potter.Hallows.Part.1.2010.part01.rar": true,
		"Harry.Potter.Hallows.Part.1.2010.part02.rar": false,
		"movie.part10.rar":                            false,
		"movie.part.rar":                              true,
	} {
		if got := IsMainArchiveFile(in); got != want {
			t.Errorf("IsMainArchiveFile(%q) = %t, want %t", in, got, want)
		}
	}
}

func TestIsAllDigits(t *testing.T) {
	for in, want := range map[string]bool{"001": true, "0": true, "": false, "01a": false, "-1": false} {
		if got := isAllDigits(in); got != want {
			t.Errorf("isAllDigits(%q) = %t, want %t", in, got, want)
		}
	}
}

func writeTarGzip(t *testing.T, path string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)

	const content = "archive member"
	if err := tw.WriteHeader(
		&tar.Header{Name: "dir/member.txt", Size: int64(len(content)), Mode: 0o644},
	); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(tw.Close(), gz.Close(), file.Close()); err != nil {
		t.Fatal(err)
	}
}

func TestUnpackArchivesWithSameStem(t *testing.T) {
	tools := []string{"gzip", "tar"}
	for toolIndex := range tools {
		tool := tools[toolIndex]
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(err)
		}
	}

	for _, legacy := range []bool{false, true} {
		name := "new"
		if legacy {
			name = "legacy"
		}

		t.Run(name, func(t *testing.T) {
			folder := t.TempDir()

			plain, err := os.Create(filepath.Join(folder, "sample.gz"))
			if err != nil {
				t.Fatal(err)
			}
			gz := gzip.NewWriter(plain)
			if _, err := gz.Write([]byte("gzip payload")); err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(gz.Close(), plain.Close()); err != nil {
				t.Fatal(err)
			}

			gzipDir := filepath.Join(folder, "sample.gz_unpack")
			tarDir := filepath.Join(folder, "sample.tar.gz_unpack")
			want := []string{gzipDir, tarDir}
			data := &config.MediaDataImportConfig{EnableUnpacking: true}

			if legacy {
				oldDir := filepath.Join(folder, "sample_unpack")
				if err := os.Mkdir(oldDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(
					filepath.Join(oldDir, "sample"),
					[]byte("gzip payload"),
					0o644,
				); err != nil {
					t.Fatal(err)
				}
				if got, err := unpackArchivesInFolder(
					t.Context(),
					folder,
					data,
				); err != nil ||
					len(got) != 0 {
					t.Fatalf(
						"single archive with existing legacy output extracted %v (%v)",
						got,
						err,
					)
				}
			}

			writeTarGzip(t, filepath.Join(folder, "sample.tar.gz"))
			got, err := unpackArchivesInFolder(t.Context(), folder, data)
			if err != nil || !slices.Equal(got, want) {
				t.Fatalf("extracted %v, want %v (%v)", got, want, err)
			}

			for path, want := range map[string]string{
				filepath.Join(gzipDir, "sample"):           "gzip payload",
				filepath.Join(tarDir, "dir", "member.txt"): "archive member",
			} {
				b, err := os.ReadFile(path)
				if err != nil || string(b) != want {
					t.Fatalf("%s contains %q, want %q (%v)", path, b, want, err)
				}
			}

			if got, err := unpackArchivesInFolder(
				t.Context(),
				folder,
				data,
			); err != nil ||
				len(got) != 0 {
				t.Fatalf("rerun extracted %v (%v)", got, err)
			}
		})
	}
}

func TestUnpackCompressedTarWithSevenZip(t *testing.T) {
	command, err := exec.LookPath("7z")
	if err != nil {
		t.Skip(err)
	}

	folder := t.TempDir()
	archive := filepath.Join(folder, "sample with spaces.tgz")
	writeTarGzip(t, archive)

	dest := filepath.Join(folder, "output with spaces")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}

	output, err := runSevenZipUnpack(t.Context(), archive, dest, command, nil)
	if err != nil {
		t.Fatalf("extracting with 7-Zip: %v\n%s", err, output)
	}
	b, err := os.ReadFile(filepath.Join(dest, "dir", "member.txt"))
	if err != nil || string(b) != "archive member" {
		t.Fatalf("unexpected extracted member %q (%v)", b, err)
	}

	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	for entryIndex := range entries {
		entry := entries[entryIndex]
		if strings.HasPrefix(entry.Name(), ".gmd_unpack-") {
			t.Fatalf("intermediate tar directory left behind: %s", entry.Name())
		}
	}
}

func TestUnpackRARWithoutExternalTools(t *testing.T) {
	src := filepath.Join("..", "..", "..", "testdata", "_ARCHIVE", "1mb.rar")
	if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
		t.Skip("local RAR fixture is missing")
	} else if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())

	dest := t.TempDir()
	if err := extractArchive(context.Background(), src, dest); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int64{"2mb.xml": 2200074, "10mb.xml": 10300154} {
		info, err := os.Stat(filepath.Join(dest, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Size() != want {
			t.Errorf("%s size = %d, want %d", name, info.Size(), want)
		}
	}
}

func TestUnpackInProgress(t *testing.T) {
	old := time.Now().Add(-2 * time.Hour)

	mk := func(t *testing.T, unpackDir string, modified time.Time) (folder, unpack string) {
		t.Helper()

		folder = t.TempDir()
		if err := os.WriteFile(filepath.Join(folder, "book.rar"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}

		unpack = filepath.Join(folder, unpackDir)
		if err := os.Mkdir(unpack, 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.Chtimes(unpack, modified, modified); err != nil {
			t.Fatal(err)
		}

		return folder, unpack
	}

	// An old _unpack folder, empty: no reason to wait (goes to no_files).
	folder, _ := mk(t, "book_unpack", old)
	if unpackInProgress(folder, nil) {
		t.Error("old empty _unpack folder counted as in progress")
	}

	// Just created by another program (NZBGet names it _unpack): wait.
	folder, _ = mk(t, "_unpack", time.Now())
	if !unpackInProgress(folder, nil) {
		t.Error("new _unpack folder not counted as in progress")
	}

	// Just finished by this run: organize it now.
	folder, unpack := mk(t, "book_unpack", time.Now())
	if unpackInProgress(folder, []string{unpack}) {
		t.Error("_unpack folder this run extracted counted as in progress")
	}

	// Being extracted by this process, whatever its time: wait.
	folder, unpack = mk(t, "book_unpack", old)
	activeUnpacks.Store(unpack, struct{}{})
	t.Cleanup(func() { activeUnpacks.Delete(unpack) })

	if !unpackInProgress(folder, nil) {
		t.Error("_unpack folder being extracted not counted as in progress")
	}

	if unpackInProgress(t.TempDir(), nil) {
		t.Error("folder without _unpack counted as in progress")
	}

	// A bogus date far ahead is no unpack in progress.
	folder, _ = mk(t, "_unpack", time.Now().AddDate(50, 0, 0))
	if unpackInProgress(folder, nil) {
		t.Error("future-dated _unpack folder counted as in progress")
	}
}

// TestArchiveSetFiles: an archive's volumes next to it belong to its set,
// other archives and files don't.
func TestArchiveSetFiles(t *testing.T) {
	dir := t.TempDir()
	names := []string{
		"movie.rar", "movie.r00", "movie.r17", "movie.nfo", "movie.sfv", "movie.rare",
		"show.part01.rar", "show.part02.rar", "show.part1.txt",
		"pics.zip", "pics.z01",
		"big.7z.001", "big.7z.002",
		"other.rar", "other.r00",
	}

	paths := make([]string, len(names))
	for nameIndex := range names {
		paths[nameIndex] = filepath.Join(dir, names[nameIndex])
	}

	writeFiles(t, paths...)

	set := func(main string) []string {
		files := archiveSetFiles(filepath.Join(dir, main))
		for fileIndex := range files {
			files[fileIndex] = filepath.Base(files[fileIndex])
		}

		slices.Sort(files)

		return files
	}

	tests := map[string][]string{
		"movie.rar":       {"movie.r00", "movie.r17", "movie.rar"},
		"show.part01.rar": {"show.part01.rar", "show.part02.rar"},
		"pics.zip":        {"pics.z01", "pics.zip"},
		"big.7z.001":      {"big.7z.001", "big.7z.002"},
	}
	for main, want := range tests {
		if got := set(main); !slices.Equal(got, want) {
			t.Errorf("archiveSetFiles(%s) = %v, want %v", main, got, want)
		}
	}
}

// TestRemoveUnpackedArchives: after an import, the unpacked archive set
// goes and the folder is cleaned up; an archive that wasn't unpacked stays.
func TestRemoveUnpackedArchives(t *testing.T) {
	dlRoot := t.TempDir()
	rel := filepath.Join(dlRoot, "Movie.2026.720p-GRP")
	sub := filepath.Join(rel, "Movie.2026.720p-GRP")
	writeFiles(t,
		filepath.Join(sub, "movie.rar"),
		filepath.Join(sub, "movie.r00"),
		filepath.Join(rel, "movie.nfo"),
	)

	if err := os.Mkdir(filepath.Join(sub, "movie.rar_unpack"), 0o755); err != nil {
		t.Fatal(err)
	}

	other := filepath.Join(dlRoot, "Other.2026-GRP")
	writeFiles(t, filepath.Join(other, "other.rar"), filepath.Join(other, "other.r00"))

	s := &Organizer{sourcepathCfg: &config.PathsConfig{Path: dlRoot, CleanupsizeMB: 50}}

	unpacked := unpackedArchives(rel, nil)
	if len(unpacked) != 1 {
		t.Fatalf("unpacked archives: %v", unpacked)
	}

	if got := unpackedArchives(other, nil); len(got) != 0 {
		t.Fatalf("archive without unpack folder counted: %v", got)
	}

	s.removeUnpackedArchives(rel, unpacked)

	if exists(rel) {
		t.Errorf("download folder %s left", rel)
	}

	if !exists(filepath.Join(other, "other.r00")) {
		t.Error("archive that wasn't unpacked removed")
	}
}
