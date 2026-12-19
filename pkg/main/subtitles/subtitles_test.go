package subtitles

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/opensubtitles"
)

// fakeClient serves search results and downloads.
type fakeClient struct {
	subs       []opensubtitles.Subtitle
	downloaded []int
	query      opensubtitles.Query
}

func (f *fakeClient) Search(
	_ context.Context,
	q opensubtitles.Query,
) ([]opensubtitles.Subtitle, error) {
	f.query = q

	return f.subs, nil
}

func (f *fakeClient) Download(_ context.Context, id int) ([]byte, error) {
	f.downloaded = append(f.downloaded, id)

	return []byte("1\n00:00:01,000 --> 00:00:02,000\nHi\n"), nil
}

// TestFetch: only the languages without a subtitle are searched; per
// language the hash match wins, then not for the hearing impaired, then
// downloads; files are saved as NAME.LANG.srt.
func TestFetch(t *testing.T) {
	dir := t.TempDir()
	video := filepath.Join(dir, "Heat (1995).mkv")

	if err := os.WriteFile(video, make([]byte, 200<<10), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		filepath.Join(dir, "Heat (1995).fr.forced.srt"),
		[]byte("x"),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	c := &fakeClient{subs: []opensubtitles.Subtitle{
		{FileID: 1, Language: "en", Downloads: 900},
		{FileID: 2, Language: "en", Downloads: 10, HashMatch: true},
		{FileID: 3, Language: "de", Downloads: 50, HearingImpaired: true},
		{FileID: 4, Language: "de", Downloads: 5},
		{FileID: 5, Language: "pt-br", Downloads: 5},
	}}

	n, err := Fetch(
		context.Background(),
		c,
		video,
		opensubtitles.Query{ImdbID: "tt0113277"},
		[]string{"en", "de", "fr", "it"},
	)
	if err != nil || n != 2 {
		t.Fatalf("saved %d: %v", n, err)
	}

	if len(c.query.Languages) != 3 || c.query.MovieHash == "" {
		t.Errorf("query: %+v", c.query)
	}

	if len(c.downloaded) != 2 || c.downloaded[0] != 2 || c.downloaded[1] != 4 {
		t.Errorf(
			"downloaded %v, want the hash match (2) and the one not for the hearing impaired (4)",
			c.downloaded,
		)
	}

	items := []string{"Heat (1995).en.srt", "Heat (1995).de.srt"}
	for itemIndex := range items {
		f := items[itemIndex]
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s not saved", f)
		}
	}

	if n, _ := Fetch(
		context.Background(),
		c,
		video,
		opensubtitles.Query{},
		[]string{"en", "de"},
	); n != 0 {
		t.Error("fetched again what is there")
	}
}

// TestHash: the size plus the little-endian words of the first and last 64 KB.
func TestHash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f.mkv")
	data := make([]byte, 256<<10)

	binary.LittleEndian.PutUint64(data[0:], 5)
	binary.LittleEndian.PutUint64(data[len(data)-8:], 7)

	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	h, err := Hash(path)
	if err != nil || h != "000000000004000c" {
		t.Errorf("hash %s: %v", h, err)
	}

	small := filepath.Join(t.TempDir(), "s.mkv")
	_ = os.WriteFile(small, []byte("x"), 0o644)

	if _, err := Hash(small); err == nil {
		t.Error("hashed a tiny file")
	}
}
