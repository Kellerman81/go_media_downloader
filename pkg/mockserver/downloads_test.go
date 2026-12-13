package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNameOfSource(t *testing.T) {
	for src, want := range map[string]string{
		"magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Some.Release.2021": "Some.Release.2021",
		"http://indexer.mock/getnzb/abc.nzb?name=Other.Release":                             "Other.Release",
		"http://host/files/Third.Release.torrent":                                           "Third.Release",
		"": "Mock.Download",
	} {
		if got := nameOfSource(src); got != want {
			t.Errorf("nameOfSource(%q) = %q, want %q", src, got, want)
		}
	}
}

func TestDownloadLifecycle(t *testing.T) {
	root := t.TempDir()
	d := newDownloads(mockOptions{downloads: root, complete: time.Minute})

	magnet := "magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567&dn=Movie.2021.1080p"
	dl := d.add("qbittorrent", "", "movies", magnet, 0)

	if dl.Hash != "0123456789abcdef0123456789abcdef01234567" || dl.Name != "Movie.2021.1080p" {
		t.Fatalf("add: hash %s name %s", dl.Hash, dl.Name)
	}

	if d.done(dl) {
		t.Fatal("done right after add")
	}

	if d.find("qbittorrent", "0123456789ABCDEF0123456789ABCDEF01234567") != dl {
		t.Error("find by upper-case hash failed")
	}

	if d.find("sabnzbd", dl.Hash) != nil {
		t.Error("find matched another client's download")
	}

	dl.Added = time.Now().Add(-2 * time.Minute)
	if !d.done(dl) {
		t.Fatal("not done after the download time")
	}

	file := filepath.Join(root, "movies", "Movie.2021.1080p", "Movie.2021.1080p.mkv")

	st, err := os.Stat(file)
	if err != nil {
		t.Fatalf("finished file: %v", err)
	}

	if time.Since(st.ModTime()) < 30*time.Minute {
		t.Errorf("finished file not back-dated: %v", st.ModTime())
	}

	if !d.remove("qbittorrent", dl.Hash) || len(d.of("qbittorrent")) != 0 {
		t.Error("remove failed")
	}
}

func TestFolderWithoutCategory(t *testing.T) {
	d := newDownloads(mockOptions{downloads: "/dl"})

	if got := d.folder(&download{Client: "sabnzbd", Name: "A/B"}); got != "/dl/A_B" {
		t.Errorf("folder = %s", got)
	}
}

func TestExtensionFor(t *testing.T) {
	for name, want := range map[string]string{
		"Author.Book.Audiobook.M4B-MOCK": ".m4b",
		"Artist.Album.FLAC-MOCK":         ".flac",
		"Author.Title.EPUB-MOCK":         ".epub",
		"Series.Issue.CBZ-MOCK":          ".cbz",
		"Movie.2021.1080p.BluRay-MOCK":   ".mkv",
	} {
		if got := extensionFor(name, ""); got != want {
			t.Errorf("extensionFor(%s) = %s, want %s", name, got, want)
		}
	}
}
