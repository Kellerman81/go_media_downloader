package tags

import (
	"bufio"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/mewkiz/flac/meta"
)

type flacPic struct {
	typ  uint32
	data []byte
}

func flacPictures(t *testing.T, path string) []flacPic {
	t.Helper()

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	br := bufio.NewReader(f)
	if _, err := io.ReadFull(br, make([]byte, 4)); err != nil {
		t.Fatal(err)
	}

	var pics []flacPic

	for {
		block, err := meta.New(br)
		if err != nil {
			t.Fatal(err)
		}

		if block.Type == meta.TypePicture {
			if err := block.Parse(); err != nil {
				t.Fatal(err)
			}

			pic := block.Body.(*meta.Picture)
			pics = append(pics, flacPic{typ: pic.Type, data: pic.Data})
		} else {
			block.Skip() //nolint:errcheck
		}

		if block.IsLast {
			return pics
		}
	}
}

// tinyPNG returns a distinct 1x1 PNG per shade (metaflac needs a real image
// to read dimensions from).
func tinyPNG(t *testing.T, shade uint8) []byte {
	t.Helper()

	img := image.NewGray(image.Rect(0, 0, 1, 1))
	img.SetGray(0, 0, color.Gray{Y: shade})

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}

func writeFile(t *testing.T, dir, name string, data []byte) string {
	t.Helper()

	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}

	return p
}

// TestFLACCoverKeepsOtherPictures: a new cover replaces only the front cover,
// and passing the existing front cover back does not touch the pictures.
func TestFLACCoverKeepsOtherPictures(t *testing.T) {
	if _, err := exec.LookPath("metaflac"); err != nil {
		t.Skip("metaflac not installed")
	}

	src, err := os.ReadFile("testdata/sample.flac")
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	path := writeFile(t, dir, "x.flac", src)

	front := tinyPNG(t, 10)
	back := tinyPNG(t, 20)
	frontPath := writeFile(t, dir, "front.bin", front)
	backPath := writeFile(t, dir, "back.bin", back)

	if out, err := exec.Command("metaflac", "--remove", "--block-type=PICTURE", path).
		CombinedOutput(); err != nil {
		t.Fatalf("metaflac remove: %v %s", err, out)
	}

	out, err := exec.Command("metaflac",
		"--import-picture-from=3|image/png|Front||"+frontPath,
		"--import-picture-from=4|image/png|Back||"+backPath,
		path).CombinedOutput()
	if err != nil {
		t.Fatalf("metaflac import: %v %s", err, out)
	}

	h := NewFLACHandler()

	before, _ := os.ReadFile(path)
	if err := h.WriteTags(
		context.Background(),
		path,
		&AudioTags{CoverData: front, CoverMIME: "image/png"},
	); err != nil {
		t.Fatal(err)
	}

	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("re-passing the existing front cover rewrote the file")
	}

	newFront := tinyPNG(t, 30)
	if err := h.WriteTags(context.Background(), path,
		&AudioTags{Title: "T", CoverData: newFront, CoverMIME: "image/png"}); err != nil {
		t.Fatal(err)
	}

	pics := flacPictures(t, path)

	var gotFront, gotBack int

	for picIndex := range pics {
		p := pics[picIndex]
		switch {
		case p.typ == 3 && bytes.Equal(p.data, newFront):
			gotFront++
		case p.typ == 4 && bytes.Equal(p.data, back):
			gotBack++
		default:
			t.Fatalf("unexpected picture type %d (%d bytes)", p.typ, len(p.data))
		}
	}

	if gotFront != 1 || gotBack != 1 {
		t.Fatalf("front=%d back=%d, want 1/1", gotFront, gotBack)
	}

	tags, err := h.ReadTags(path)
	if err != nil || tags.Title != "T" {
		t.Fatalf("title not written: %v %+v", err, tags)
	}
}

// bytesPerOp returns the average bytes allocated per call of fn over iters runs.
func bytesPerOp(tb testing.TB, iters int, fn func()) uint64 {
	tb.Helper()

	runtime.GC()

	var m0, m1 runtime.MemStats

	runtime.ReadMemStats(&m0)

	for range iters {
		fn()
	}

	runtime.ReadMemStats(&m1)

	return (m1.TotalAlloc - m0.TotalAlloc) / uint64(iters)
}

// TestFLACCoverFromID3v2: a FLAC file whose cover is only in the ID3v2
// tag in front of the stream gets that cover.
func TestFLACCoverFromID3v2(t *testing.T) {
	src, err := os.ReadFile(testFLACSample)
	if err != nil {
		t.Skipf("sample %s not available (%v)", testFLACSample, err)
	}

	h := NewFLACHandler()
	if own, err := h.ReadTagsWithCover(testFLACSample); err != nil || len(own.CoverData) != 0 {
		t.Skipf("sample has a picture block or can't be read (%v)", err)
	}

	png := tinyPNG(t, 20)
	body := append(append([]byte{0}, "image/png\x00\x03\x00"...), png...)
	frame := append(
		[]byte{
			'A',
			'P',
			'I',
			'C',
			byte(len(body) >> 24),
			byte(len(body) >> 16),
			byte(len(body) >> 8),
			byte(len(body)),
			0,
			0,
		},
		body...)
	size := len(frame)
	id3 := append([]byte{
		'I', 'D', '3', 3, 0, 0,
		byte(size >> 21 & 0x7f), byte(size >> 14 & 0x7f), byte(size >> 7 & 0x7f), byte(size & 0x7f),
	}, frame...)
	path := writeFile(t, t.TempDir(), "id3cover.flac", append(id3, src...))

	got, err := h.ReadTagsWithCover(path)
	if err != nil || !bytes.Equal(got.CoverData, png) || got.CoverMIME != "image/png" {
		t.Fatalf("cover %d bytes %q, err %v", len(got.CoverData), got.CoverMIME, err)
	}
}

// TestFLACWithID3v2 reads and tags a FLAC file with an ID3v2 tag in front
// of the stream, as some rippers write it.
func TestFLACWithID3v2(t *testing.T) {
	src, err := os.ReadFile(testFLACSample)
	if err != nil {
		t.Skipf("sample %s not available (%v)", testFLACSample, err)
	}

	frame := append([]byte("TIT2\x00\x00\x00\x06\x00\x00\x00"), "Hello"...)
	id3 := append([]byte{'I', 'D', '3', 3, 0, 0, 0, 0, 0, byte(len(frame))}, frame...)
	path := writeFile(t, t.TempDir(), "id3.flac", append(id3, src...))

	h := NewFLACHandler()

	want, err := h.ReadTags(testFLACSample)
	if err != nil {
		t.Fatal(err)
	}

	got, err := h.ReadTags(path)
	if err != nil {
		t.Fatalf("ReadTags: %v", err)
	}

	if got.Title != want.Title || got.SampleRate != want.SampleRate {
		t.Errorf("read %q %d, want %q %d", got.Title, got.SampleRate, want.Title, want.SampleRate)
	}

	if _, err := exec.LookPath("metaflac"); err != nil {
		return
	}

	if err := h.WriteTags(context.Background(), path, &AudioTags{
		Title:     "Neu",
		CoverData: tinyPNG(t, 10),
		CoverMIME: "image/png",
	}); err != nil {
		t.Fatalf("WriteTags: %v", err)
	}

	if got, err = h.ReadTagsWithCover(
		path,
	); err != nil || got.Title != "Neu" ||
		len(got.CoverData) == 0 {
		t.Errorf(
			"after WriteTags: %v, title %q, cover %d bytes",
			err,
			got.Title,
			len(got.CoverData),
		)
	}
}

func TestFLACReadTags(t *testing.T) {
	if _, err := os.Stat(testFLACSample); err != nil {
		t.Skipf("sample %s not available (%v) - skipping", testFLACSample, err)
	}

	h := NewFLACHandler()

	tags, err := h.ReadTags(testFLACSample)
	if err != nil {
		t.Fatalf("ReadTags: %v", err)
	}

	t.Logf("flac tags: title=%q artist=%q album=%q ch=%d rate=%d depth=%d dur=%s",
		tags.Title, tags.Artist, tags.Album,
		tags.Channels, tags.SampleRate, tags.BitDepth, tags.Duration)

	// StreamInfo must always yield audio properties.
	if tags.SampleRate == 0 || tags.Channels == 0 {
		t.Errorf("expected non-zero sample rate/channels from StreamInfo, got %d/%d",
			tags.SampleRate, tags.Channels)
	}

	// ReadTags must not carry cover art (that's ReadTagsWithCover's job).
	if len(tags.CoverData) != 0 {
		t.Errorf("ReadTags returned %d bytes of cover data, want 0", len(tags.CoverData))
	}
}

// TestFLACReadTagsRAM shows the PICTURE-skip optimization: metadata-only ReadTags
// should allocate far less than ReadTagsWithCover when the file embeds cover art.
func TestFLACReadTagsRAM(t *testing.T) {
	if _, err := os.Stat(testFLACSample); err != nil {
		t.Skipf("sample %s not available (%v) - skipping", testFLACSample, err)
	}

	h := NewFLACHandler()

	metaBytes := bytesPerOp(t, 50, func() {
		if _, err := h.ReadTags(testFLACSample); err != nil {
			t.Fatalf("ReadTags: %v", err)
		}
	})

	coverBytes := bytesPerOp(t, 50, func() {
		if _, err := h.ReadTagsWithCover(testFLACSample); err != nil {
			t.Fatalf("ReadTagsWithCover: %v", err)
		}
	})

	t.Logf("FLAC ReadTags (no cover): %d bytes/op", metaBytes)
	t.Logf("FLAC ReadTagsWithCover:  %d bytes/op", coverBytes)
}

func TestFLACBuildTagArgsPreservesUnset(t *testing.T) {
	args := (&FLACHandler{}).buildTagArgs(&AudioTags{Title: "T", TrackNumber: 2, TotalTracks: 10})
	joined := logger.JoinStringsSep(args, " ")

	wants := []string{
		"--remove-tag=TITLE", "--remove-tag=TRACKNUMBER", "--remove-tag=TRACK",
		"--remove-tag=TRACKTOTAL", "--set-tag=TITLE=T", "--set-tag=TRACKNUMBER=02",
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %v", want, args)
		}
	}

	unwanteds := []string{"--remove-all-tags", "ARTIST", "REPLAYGAIN", "COMMENT"}
	for unwantedIndex := range unwanteds {
		unwanted := unwanteds[unwantedIndex]
		if strings.Contains(joined, unwanted) {
			t.Errorf("unexpected %q in %v", unwanted, args)
		}
	}

	// Removes must precede sets (metaflac applies shorthand ops in order).
	lastRemove, firstSet := -1, len(args)

	for argumentIndex := range args {
		if strings.HasPrefix(args[argumentIndex], "--remove-tag=") {
			lastRemove = argumentIndex
		} else if firstSet == len(args) {
			firstSet = argumentIndex
		}
	}

	if lastRemove > firstSet {
		t.Error("remove after set")
	}
}

// TestFLACTagsWithNUL: some rippers end the values with a NUL character, which
// metaflac can't get as an argument. It is dropped when reading and writing.
func TestFLACTagsWithNUL(t *testing.T) {
	if _, err := exec.LookPath("metaflac"); err != nil {
		t.Skip("metaflac not installed")
	}

	data, err := os.ReadFile("testdata/sample.flac")
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "nul.flac")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	if out, err := exec.Command("metaflac", "--remove-all-tags",
		"--set-tag=ARTIST=The Band~", "--set-tag=ALBUM=One~Two~", path).CombinedOutput(); err != nil {
		t.Fatalf("metaflac: %v %s", err, out)
	}

	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	data = bytes.Replace(data, []byte("The Band~"), []byte("The Band\x00"), 1)
	data = bytes.Replace(data, []byte("One~Two~"), []byte("One\x00Two\x00"), 1)

	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := ReadTags(path)
	if err != nil {
		t.Fatal(err)
	}

	if got.Artist != "The Band" || got.Album != "One/Two" {
		t.Errorf("read %q, %q", got.Artist, got.Album)
	}

	err = WriteTags(t.Context(), path, &AudioTags{Artist: "The Band\x00", Album: "New\x00", Title: "Song"})
	if err != nil {
		t.Fatal(err)
	}

	got, err = ReadTags(path)
	if err != nil {
		t.Fatal(err)
	}

	if got.Artist != "The Band" || got.Album != "New" || got.Title != "Song" {
		t.Errorf("after writing %q, %q, %q", got.Artist, got.Album, got.Title)
	}
}
