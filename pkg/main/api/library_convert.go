package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/mtstrings"
	"github.com/Kellerman81/go_media_downloader/pkg/main/structure"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The Library's convert action: an admin converts a file of a movie,
// episode, album or audiobook (or all files of an album or audiobook) with
// a conversion template, as the import does with convert_video and
// convert_audio. Movies and episodes are then renamed by the naming
// template (codec and resolution are part of the names), audio files keep
// their name with the new extension. The original is deleted, or kept
// next to the new file.

// libConvertKinds are the conversion kind of each library type that has
// conversions.
var libConvertKinds = map[string]string{
	"movie":     convert.KindVideo,
	"series":    convert.KindVideo,
	"album":     convert.KindAudio,
	"audiobook": convert.KindAudio,
}

// libConvertJobPrefix starts the names of the Library's conversion jobs on
// the Data queue (the Conversions page lists them).
const libConvertJobPrefix = "Convert "

// libConvertFile is a file row to convert.
type libConvertFile struct {
	ID       uint   `db:"id"`
	Location string `db:"location"`
	Entry    uint   `db:"entry"`
}

// libConvertButton opens the convert dialog for a file (part "file") or
// all files of the entry (part "entry"); "" for types without conversion.
func libConvertButton(k *libKind, part string, id uint, label string) gomponents.Node {
	kind := libConvertKinds[k.Type]
	if kind == "" {
		return nil
	}

	title := t("Convert this file")
	if part == "entry" {
		title = t("Convert all files")
	}

	return html.Button(
		html.Type("button"),
		html.Class("btn btn-sm btn-outline-secondary py-0 me-1 lib-admin"),
		html.Title(title),
		gomponents.Attr("aria-label", title),
		gomponents.Attr("onclick", fmt.Sprintf(
			"libConvert(%s, %s, %d, %s, %s)",
			jsString(k.Type), jsString(part), id, jsString(label),
			jsString(logger.JoinStringsSep(convert.Names(kind), ",")),
		)),
		html.I(html.Class("fa-solid fa-right-left")),
		gomponents.If(
			part == "entry",
			html.Span(html.Class("ms-1"), gomponents.Text(t("Convert"))),
		),
	)
}

// HandleLibraryConvert starts the conversion of a file row (part=file) or
// of all files of a list entry (part=entry) with the template, keeping the
// original when keep=1 (/library/convert). Only IDs are taken, never
// paths. It answers once the job is queued.
func HandleLibraryConvert(c *gin.Context) {
	k := libKindByType(c.PostForm("type"))
	part := c.PostForm("part")
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	keep := c.PostForm("keep") == "1"

	if k == nil || libConvertKinds[k.Type] == "" || err != nil ||
		(part != "file" && part != "entry") {
		c.JSON(http.StatusNotFound, gin.H{"error": t("unknown entry or file")})

		return
	}

	tpl := convert.Get(c.PostForm("template"), libConvertKinds[k.Type])
	if tpl == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown conversion template.")})

		return
	}

	files := libConvertFiles(k, part, &id)
	if len(files) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": t("No file to convert.")})

		return
	}

	entry := uint64(files[0].Entry)
	if !keep && groupDisables(k, &entry, groupFileDelete) {
		c.JSON(http.StatusForbidden, gin.H{
			"error": t("Deleting files is switched off for this media group: keep the original."),
		})

		return
	}

	name := logger.JoinStrings(libConvertJobPrefix, filepath.Base(files[0].Location))
	if len(files) > 1 {
		name = logger.JoinStrings(
			libConvertJobPrefix,
			strconv.Itoa(len(files)),
			" files of ",
			filepath.Base(filepath.Dir(files[0].Location)),
		)
	}

	if err := worker.Dispatch(name, func(_ uint32, ctx context.Context) error {
		return libConvertRun(ctx, k, files, tpl, keep)
	}, worker.QueueData); err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"queued": len(files)})
}

// libConvertFiles are the file rows of a file row ID or of an entry; a
// file of several episodes once.
func libConvertFiles(k *libKind, part string, id *uint64) []libConvertFile {
	// Grouped too: min(id) of no row would be a row.
	where := " WHERE id = ? GROUP BY location"
	if part == "entry" {
		where = logger.JoinStrings(" WHERE ", k.FilesFK, " = ? GROUP BY location ORDER BY location")
	}

	return database.StructscanT[libConvertFile](
		false,
		0,
		logger.JoinStrings(
			"SELECT min(id) AS id, location, ",
			k.FilesFK,
			" AS entry FROM ",
			k.Files,
			where,
		),
		id,
	)
}

// libConvertRun converts the files one after the other (one conversion at
// a time, shared with the import's); the first error ends the job after
// the files before it are done.
func libConvertRun(
	ctx context.Context,
	k *libKind,
	files []libConvertFile,
	tpl *convert.Template,
	keep bool,
) error {
	for fileIndex := range files {
		f := &files[fileIndex]

		err := libConvertOne(ctx, k, f, tpl, keep)
		if errors.Is(err, convert.ErrCanceled) {
			logger.Logtype("info", 0).
				Str(logger.StrFile, f.Location).
				Msg("Library: conversion cancelled")

			continue
		}

		if err != nil {
			logger.Logtype("error", 0).
				Err(err).
				Str(logger.StrFile, f.Location).
				Str("template", tpl.Name).
				Msg("Library: conversion failed")

			return fmt.Errorf("%s: %w", filepath.Base(f.Location), err)
		}
	}

	return nil
}

// libConvertOne converts one file, renames it and points its row at it.
func libConvertOne(
	ctx context.Context,
	k *libKind,
	f *libConvertFile,
	tpl *convert.Template,
	keep bool,
) error {
	if _, err := os.Stat(f.Location); err != nil {
		return err
	}

	cctx, done, err := convert.Turn(ctx, f.Location, tpl, convert.SourceLibrary)
	if err != nil {
		return err
	}

	out, err := convert.File(cctx, f.Location, tpl, convert.Options{Keep: keep})

	done()

	if err != nil {
		return err
	}

	cfgp := libEntryMedia(k, &f.Entry)

	if libConvertKinds[k.Type] == convert.KindAudio {
		if err := database.UpdateConvertedAudioFile(k.Files, &f.ID, &out); err != nil {
			return err
		}
	} else if err := libConvertVideoRow(ctx, k, f, cfgp, &out, keep); err != nil {
		return err
	}

	libConvertCache(cfgp, f.Location, out, keep)

	logger.Logtype("info", 0).
		Str(logger.StrFile, f.Location).
		Str("target", out).
		Str("template", tpl.Name).
		Bool("kept", keep).
		Msg("Library: converted")

	return nil
}

// libConvertVideoRow renames a converted movie or episode file by the
// naming template (its companion files too, when the original is gone)
// and updates its rows. Without a name from the template the file keeps
// its name and the row gets the new location.
func libConvertVideoRow(
	ctx context.Context,
	k *libKind,
	f *libConvertFile,
	cfgp *config.MediaTypeConfig,
	out *string,
	keep bool,
) error {
	v := structure.ConvertedVideo{Path: *out, Series: k.Type == "series"}

	if v.Series {
		if row, err := database.Structscan[libConvertSerie](
			`SELECT s.listname, s.rootpath, s.id AS serie_id, s.dbserie_id, f.serie_episode_id
			FROM serie_episode_files f INNER JOIN series s ON s.id = f.serie_id WHERE f.id = ?`,
			false,
			&f.ID,
		); err == nil {
			v.Listname, v.Rootpath, v.SerieID, v.DbserieID, v.DbID = row.Listname, row.Rootpath, row.SerieID, row.DbserieID, row.EpisodeID
		}
	} else if row, err := database.Structscan[libConvertMovie](
		"SELECT listname, rootpath, dbmovie_id FROM movies WHERE id = ?",
		false,
		&f.Entry,
	); err == nil {
		v.Listname, v.Rootpath, v.DbID = row.Listname, row.Rootpath, row.DbmovieID
	}

	var (
		name string
		m    *database.ParseInfo
		err  = errors.New("no media group for the list")
	)

	if cfgp != nil {
		name, m, err = structure.NameConvertedVideo(ctx, cfgp, &v)
	}

	if err != nil {
		logger.Logtype("warn", 0).
			Err(err).
			Str(logger.StrFile, *out).
			Msg("Library: converted file keeps its name")
	} else {
		defer m.Close()

		ext := filepath.Ext(*out)

		target := filepath.Join(filepath.Dir(*out), logger.JoinStrings(name, ext))
		if !strings.EqualFold(target, *out) {
			if _, err := os.Stat(target); err == nil {
				target = convert.FreeName(filepath.Join(filepath.Dir(*out), name), ext)
			}

			if err := os.Rename(*out, target); err != nil {
				return err
			}

			if !keep {
				libRenameCompanions(f.Location, target)
			}

			*out = target
		}
	}

	return database.UpdateConvertedVideoFile(k.Files, &f.Location, out, m)
}

// libConvertMovie and libConvertSerie are what naming a converted file
// needs of its movie or series.
type libConvertMovie struct {
	Listname  string `db:"listname"`
	Rootpath  string `db:"rootpath"`
	DbmovieID uint   `db:"dbmovie_id"`
}

type libConvertSerie struct {
	Listname  string `db:"listname"`
	Rootpath  string `db:"rootpath"`
	SerieID   uint   `db:"serie_id"`
	DbserieID uint   `db:"dbserie_id"`
	EpisodeID uint   `db:"serie_episode_id"`
}

// libRenameCompanions renames the files beside a video that carry its name
// (subtitles "Name.de.srt", "Name.nfo") to the new name.
func libRenameCompanions(old, renamed string) {
	dir := filepath.Dir(old)
	oldBase := strings.TrimSuffix(filepath.Base(old), filepath.Ext(old))
	newBase := strings.TrimSuffix(filepath.Base(renamed), filepath.Ext(renamed))

	entries, err := os.ReadDir(dir)
	if err != nil || oldBase == newBase {
		return
	}

	for entryIndex := range entries {
		e := entries[entryIndex]

		rest, ok := strings.CutPrefix(e.Name(), logger.JoinStrings(oldBase, "."))
		if !ok || e.IsDir() || convert.KindOf(e.Name()) == convert.KindVideo {
			continue
		}

		target := filepath.Join(dir, logger.JoinStrings(newBase, ".", rest))
		if _, err := os.Stat(target); err == nil {
			continue
		}

		if err := os.Rename(filepath.Join(dir, e.Name()), target); err != nil {
			logger.Logtype("warn", 0).
				Err(err).
				Str(logger.StrFile, e.Name()).
				Msg("Library: companion file not renamed")
		}
	}
}

// libConvertCache puts the new file into the file cache; the original
// leaves it unless it was kept (a kept original then doesn't count as a
// new file to import).
func libConvertCache(cfgp *config.MediaTypeConfig, old, out string, keep bool) {
	g := config.GetSettingsGeneral()
	if cfgp == nil || g == nil || (!g.UseMediaCache && !g.UseFileCache) {
		return
	}

	files := mtstrings.GetStringsMap(cfgp.IsType, logger.CacheFiles)
	if !keep {
		database.SlicesCacheContainsDelete(files, old)
	}

	database.AppendCache(files, out)
}

// libEntryMedia is the media group whose lists hold the entry.
func libEntryMedia(k *libKind, entry *uint) *config.MediaTypeConfig {
	list := database.Getdatarow[string](
		false,
		logger.JoinStrings("SELECT listname FROM ", k.entryTable(), " WHERE id = ?"),
		entry,
	)

	var found *config.MediaTypeConfig

	config.RangeSettingsMediaBreak(func(name string, media *config.MediaTypeConfig) bool {
		if !strings.HasPrefix(name, k.Prefix) {
			return false
		}

		for listIndex := range media.Lists {
			if strings.EqualFold(media.Lists[listIndex].Name, list) {
				found = media

				return true
			}
		}

		return false
	})

	return found
}
