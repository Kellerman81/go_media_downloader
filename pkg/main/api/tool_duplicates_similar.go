package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

// Similar pictures: a 64-bit difference hash of each picture's grid
// thumbnail (scaled to 9×8 gray by ffmpeg: a bit per neighbouring pixel
// pair, set when the left one is brighter). Resized, re-saved or slightly
// edited copies differ in few bits; the precision is how many may differ.

// dupPrecisions are the choices of the similar mode, strictest first.
var dupPrecisions = []struct {
	Name, Label string
	Distance    int // differing bits allowed
}{
	{"exact", t("Exact"), 0},
	{"high", t("High"), 6},
	{"medium", t("Medium"), 10},
	{"low", t("Low"), 15},
}

const dupDefaultPrecision = "high"

// dupPrecision is the precision of name (default: high).
func dupPrecision(name string) (string, int) {
	items := dupPrecisions
	for itemIndex := range items {
		p := items[itemIndex]
		if p.Name == name {
			return p.Name, p.Distance
		}
	}

	return dupPrecision(dupDefaultPrecision)
}

// dupHashWorkers is how many ffmpeg runs hash thumbnails at once.
const dupHashWorkers = 4

// dupHashMu serializes the hash cache file of concurrent searches.
var dupHashMu sync.Mutex

func dupHashFile() string { return filepath.Join(photos.CacheDir(), "similar-hashes.json") }

// loadDupHashes reads the cache: "<id>-<mtime>" → hash.
func loadDupHashes() map[string]uint64 {
	dupHashMu.Lock()
	defer dupHashMu.Unlock()

	out := map[string]uint64{}

	if b, err := os.ReadFile(dupHashFile()); err == nil {
		_ = json.Unmarshal(b, &out)
	}

	return out
}

func saveDupHashes(h map[string]uint64) {
	dupHashMu.Lock()
	defer dupHashMu.Unlock()

	b, err := json.Marshal(h)
	if err != nil {
		return
	}

	tmp := logger.JoinStrings(dupHashFile(), ".tmp")
	if err := os.MkdirAll(filepath.Dir(tmp), 0o755); err != nil {
		return
	}

	if err := os.WriteFile(tmp, b, 0o644); err == nil {
		_ = os.Rename(tmp, dupHashFile())
	}
}

// pictureHashes hashes the pictures' grid thumbnails (made when missing),
// from the cache where the picture is unchanged. Pictures whose thumbnail
// can't be made or read have no entry.
func pictureHashes(ctx context.Context, files []dupFile, pr *dupProgress) map[uint]uint64 {
	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		logger.Logtype("error", 0).Err(err).Msg("Duplicates: similar pictures need ffmpeg")

		return nil
	}

	cache := loadDupHashes()
	key := func(f *dupFile) string {
		return logger.JoinStrings(strconv.FormatUint(uint64(f.ID), 10), "-", strconv.FormatInt(f.Mtime, 36))
	}

	var (
		mu     sync.Mutex
		hashes = make(map[uint]uint64, len(files))
		fresh  = map[string]uint64{}
		jobs   = make(chan *dupFile)
		wg     sync.WaitGroup
	)

	for range dupHashWorkers {
		wg.Go(func() {
			for f := range jobs {
				h, err := thumbHash(ctx, ffmpeg, f)

				pr.done.Add(1)

				if err != nil {
					continue
				}

				mu.Lock()

				hashes[f.ID], fresh[key(f)] = h, h
				mu.Unlock()
			}
		})
	}

	for fileIndex := range files {
		f := &files[fileIndex]
		if h, ok := cache[key(f)]; ok {
			hashes[f.ID] = h

			pr.done.Add(1)

			continue
		}

		if ctx.Err() != nil {
			break
		}

		jobs <- f
	}

	close(jobs)
	wg.Wait()

	if len(fresh) > 0 {
		// Only pictures that still exist stay in the file.
		keep := make(map[string]uint64, len(files))
		for fileIndex2 := range files {
			if h, ok := cache[key(&files[fileIndex2])]; ok {
				keep[key(&files[fileIndex2])] = h
			}
		}

		for freshKey, h := range fresh {
			keep[freshKey] = h
		}

		saveDupHashes(keep)
	}

	return hashes
}

var errDupThumb = errors.New("no thumbnail")

// thumbHash is the difference hash of a picture's grid thumbnail.
func thumbHash(ctx context.Context, ffmpeg string, f *dupFile) (uint64, error) {
	p := &database.Picture{ID: f.ID, Location: f.Location, FileMtime: f.Mtime}

	thumb := photos.ThumbPath(p, photos.SizeGrid)
	if _, err := os.Stat(thumb); err != nil {
		// Made like the grid makes it: with the picture's orientation.
		full, err := database.GetPicture(&f.ID)
		if err != nil || full == nil {
			return 0, errDupThumb
		}

		if thumb, err = photos.Thumb(ctx, full, photos.SizeGrid); err != nil {
			return 0, err
		}
	}

	out, err := exec.CommandContext(
		ctx,
		ffmpeg,
		"-hide_banner",
		"-v",
		"error",
		"-i",
		thumb,
		"-vf",
		"scale=9:8:flags=area,format=gray",
		"-frames:v",
		"1",
		"-f",
		"rawvideo",
		"pipe:1",
	).Output()
	if err != nil {
		return 0, err
	}

	return dHash(out)
}

// dHash turns 9×8 gray pixels into the hash.
func dHash(px []byte) (uint64, error) {
	if len(px) != 72 {
		return 0, errDupThumb
	}

	var h uint64

	for r := range 8 {
		for c := range 8 {
			h <<= 1
			if px[r*9+c] > px[r*9+c+1] {
				h |= 1
			}
		}
	}

	return h, nil
}

// similarSets are the pictures whose hashes differ in at most distance
// bits, joined transitively, largest best picture first.
func similarSets(ctx context.Context, files []dupFile, distance int, pr *dupProgress) [][]dupFile {
	pr.total.Store(int64(len(files)))

	hashes := pictureHashes(ctx, files, pr)

	var (
		idx []int // files with a hash
		hs  []uint64
	)

	for fileIndex := range files {
		if h, ok := hashes[files[fileIndex].ID]; ok {
			idx, hs = append(idx, fileIndex), append(hs, h)
		}
	}

	parent := make([]int, len(idx))
	for parentIndex := range parent {
		parent[parentIndex] = parentIndex
	}

	var find func(int) int = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}

		return i
	}

	for a := range hs {
		if a%1024 == 0 && ctx.Err() != nil {
			return nil
		}

		for b := a + 1; b < len(hs); b++ {
			if bits.OnesCount64(hs[a]^hs[b]) <= distance {
				if ra, rb := find(a), find(b); ra != rb {
					parent[rb] = ra
				}
			}
		}
	}

	groups := map[int][]dupFile{}
	for elementIndex := range idx {
		r := find(elementIndex)

		groups[r] = append(groups[r], files[idx[elementIndex]])
	}

	var sets [][]dupFile

	for _, g := range groups {
		if len(g) > 1 {
			sets = append(sets, markBest(g))
		}
	}

	slices.SortFunc(sets, func(a, b []dupFile) int {
		return cmp.Or(cmp.Compare(b[0].Size, a[0].Size), cmp.Compare(a[0].ID, b[0].ID))
	})

	return sets
}
