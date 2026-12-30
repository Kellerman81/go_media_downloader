package games

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/screenscraper"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Covers of ROMs come from ScreenScraper, which identifies a file by its
// CRC32: the best file of each game first, at most game_cover_lookups_per_day,
// a request every ~1.2 s (a free account gets one at a time).

// maxCRCFile is the largest file whose CRC is computed (bigger ones are
// identified by name and size only).
const maxCRCFile = 256 << 20

var (
	coverMu    sync.Mutex
	coverDay   string
	coverCount int
)

// romIdentity is a game file's CRC32 (hex), name and size; inside a ZIP
// those of the first file, read from the ZIP's directory.
func romIdentity(path string) (string, string, int64, error) {
	if strings.EqualFold(filepath.Ext(path), ".zip") {
		z, err := zip.OpenReader(path)
		if err != nil {
			return "", "", 0, err
		}
		defer z.Close()

		items := z.File
		for itemIndex := range items {
			f := items[itemIndex]
			if !f.FileInfo().IsDir() {
				return fmt.Sprintf(
						"%08X",
						f.CRC32,
					), filepath.Base(
						f.Name,
					), int64(
						f.UncompressedSize64,
					), nil
			}
		}

		return "", "", 0, errors.New("empty zip")
	}

	st, err := os.Stat(path)
	if err != nil {
		return "", "", 0, err
	}

	if st.Size() > maxCRCFile {
		return "", filepath.Base(path), st.Size(), nil
	}

	f, err := os.Open(path)
	if err != nil {
		return "", "", 0, err
	}
	defer f.Close()

	h := crc32.NewIEEE()
	if _, err := io.Copy(h, f); err != nil {
		return "", "", 0, err
	}

	return fmt.Sprintf("%08X", h.Sum32()), filepath.Base(path), st.Size(), nil
}

// coverDir is where looked-up covers are kept.
func coverDir() string { return filepath.Join(filepath.Dir(ejsDir()), "..", "gamecovers", "ss") }

// LookupCovers asks ScreenScraper about games without a cover, within the
// day's budget; it stops at the quota.
func LookupCovers(ctx context.Context) {
	g := config.GetSettingsGeneral()
	if g == nil || g.ScreenScraperDevID == "" || g.ScreenScraperDevPassword == "" {
		return
	}

	cred := screenscraper.Credentials{
		DevID: g.ScreenScraperDevID, DevPassword: g.ScreenScraperDevPassword,
		User: g.ScreenScraperUser, Password: g.ScreenScraperPassword,
	}

	coverMu.Lock()
	defer coverMu.Unlock()

	if today := time.Now().Format(time.DateOnly); coverDay != today {
		coverDay, coverCount = today, 0
	}

	budget := g.GameCoverLookups - coverCount
	if budget <= 0 {
		return
	}

	found, missing := 0, 0

	games := database.GamesWithoutCover(new(min(budget, 500)))
	for gameIndex := range games {
		game := games[gameIndex]

		if ctx.Err() != nil {
			break
		}

		// A system ScreenScraper has no id for here (download-only consoles):
		// their covers come with the IGDB details.
		if screenscraper.Systems[game.System] == 0 {
			database.SetGameMatch(&game.ID, new(uint(0)), new("-"), new(""))

			continue
		}

		crc, name, size, err := romIdentity(game.Location)
		if err != nil {
			database.SetGameMatch(&game.ID, new(uint(0)), new("-"), new(""))

			continue
		}

		if crc == "" {
			crc = "-"
		}

		coverCount++

		res, err := screenscraper.Lookup(
			ctx,
			cred,
			screenscraper.Systems[game.System],
			strings.Trim(crc, "-"),
			name,
			size,
		)

		switch {
		case errors.Is(err, screenscraper.ErrQuota):
			coverCount = g.GameCoverLookups

			logger.Logtype("info", 0).
				Msg("Games: ScreenScraper quota reached, covers continue tomorrow")

			return

		case errors.Is(err, screenscraper.ErrNotFound):
			database.SetGameMatch(&game.ID, new(uint(0)), &crc, new(""))

			missing++

		case err != nil:
			logger.Logtype("warn", 0).
				Err(err).
				Str("file", game.Location).
				Msg("Games: cover lookup failed")

			return

		default:
			cover := ""
			if res.BoxURL != "" {
				cover, err = saveCover(ctx, res)
				if err != nil {
					logger.Logtype("warn", 0).
						Err(err).
						Str("file", game.Location).
						Msg("Games: cover not saved")
				}
			}

			database.SetGameMatch(&game.ID, &res.ID, &crc, &cover)

			found++
		}

		select {
		case <-ctx.Done():
		case <-time.After(1200 * time.Millisecond):
		}
	}

	if found+missing > 0 {
		logger.Logtype("info", 0).Int("found", found).Int("unknown", missing).Msg("Games: covers")
	}
}

// saveCover keeps a ScreenScraper picture (named by the game's id: the
// variants of a game share it).
func saveCover(ctx context.Context, res *screenscraper.Game) (string, error) {
	dir := coverDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	exts := []string{".png", ".jpg"}
	for extIndex := range exts {
		ext := exts[extIndex]
		if p := filepath.Join(
			dir,
			logger.JoinStrings(strconv.FormatUint(uint64(res.ID), 10), ext),
		); fileExists(
			p,
		) {
			return p, nil
		}
	}

	b, err := screenscraper.Fetch(ctx, res.BoxURL)
	if err != nil {
		return "", err
	}

	ext := ".png"
	if http.DetectContentType(b) == "image/jpeg" {
		ext = ".jpg"
	}

	p := filepath.Join(dir, logger.JoinStrings(strconv.FormatUint(uint64(res.ID), 10), ext))

	return p, os.WriteFile(p, b, 0o644)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
