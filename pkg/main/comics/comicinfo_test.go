package comics

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// writeTaggedZip writes a CBZ with one page and a ComicInfo.xml.
func writeTaggedZip(t *testing.T, file, comicInfo string) {
	t.Helper()

	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}

	z := zip.NewWriter(f)
	w, _ := z.Create("001.jpg")
	_, _ = w.Write([]byte("img"))

	if comicInfo != "" {
		w, _ = z.Create("ComicInfo.xml")
		_, _ = w.Write([]byte(comicInfo))
	}

	z.Close()
	f.Close()
}

// TestReadComicInfo: the tags and the Comic Vine issue from the address or
// the notes ComicTagger and Mylar write; an untagged archive has none.
func TestReadComicInfo(t *testing.T) {
	dir := t.TempDir()
	tagged := filepath.Join(dir, "scan0001.cbz")
	writeTaggedZip(
		t,
		tagged,
		`<?xml version="1.0"?><ComicInfo><Series>Saga</Series><Number>012</Number><Volume>2012</Volume>`+
			`<Year>2013</Year><Publisher>Image</Publisher><Web>https://comicvine.gamespot.com/saga-12/4000-412345/</Web></ComicInfo>`,
	)

	ci, err := ReadComicInfo(t.Context(), tagged)
	if err != nil || ci.Series != "Saga" || ci.Number != "012" || ci.Year != 2013 ||
		ci.VolumeYear() != 2012 ||
		ci.ComicVineIssueID() != "412345" {
		t.Fatalf("tagged: %+v %v", ci, err)
	}

	for notes, want := range map[string]string{
		"Tagged with ComicTagger 1.5 using info from Comic Vine on 2024-01-01. [Issue ID 998]": "998",
		"Tagged with Mylar [CVDB777]":                                   "777",
		"Tagged with ComicTagger using info from Metron. [Issue ID 55]": "",
	} {
		if got := (&ComicInfo{Notes: notes}).ComicVineIssueID(); got != want {
			t.Errorf("%q: %q, want %q", notes, got, want)
		}
	}

	plain := filepath.Join(dir, "plain.cbz")
	writeTaggedZip(t, plain, "")

	if _, err := ReadComicInfo(t.Context(), plain); !errors.Is(err, ErrNoComicInfo) {
		t.Errorf("untagged: %v", err)
	}
}
