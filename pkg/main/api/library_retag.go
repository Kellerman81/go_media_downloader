package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// Retagging from the Library: cover, lyrics and tags of an album, an
// audiobook or one of its files, written to the files.

// libRetagType reports whether the files of a library type have audio tags.
func libRetagType(k *libKind) bool { return k.Type == "album" || k.Type == "audiobook" }

// libRetagButton retags a file (part "file") or all files of the entry (part
// "entry"); nothing for types without audio tags.
func libRetagButton(k *libKind, part string, id uint, label string) gomponents.Node {
	if !libRetagType(k) {
		return nil
	}

	title := t("Write cover, lyrics and tags to this file")
	if part == "entry" {
		title = t("Write cover, lyrics and tags to all files")
	}

	return html.Button(
		html.Type("button"),
		html.Class("btn btn-sm btn-outline-secondary py-0 me-1 lib-admin"),
		html.Title(title),
		gomponents.Attr("aria-label", title),
		gomponents.Attr("onclick", fmt.Sprintf(
			"libRetag(%s, %s, %d, %s)", jsString(k.Type), jsString(part), id, jsString(label),
		)),
		html.I(html.Class("fa-solid fa-tags")),
		gomponents.If(
			part == "entry",
			html.Span(html.Class("ms-1"), gomponents.Text(t("Retag"))),
		),
	)
}

// HandleLibraryRetag queues the retag of a file row (part=file) or of all
// files of an entry (part=entry) (POST /library/retag). Only IDs are taken,
// never paths.
func HandleLibraryRetag(c *gin.Context) {
	k := libKindByType(c.PostForm("type"))
	part := c.PostForm("part")
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)

	if k == nil || !libRetagType(k) || err != nil || (part != "file" && part != "entry") {
		c.JSON(http.StatusNotFound, gin.H{"error": t("unknown entry or file")})

		return
	}

	files := libConvertFiles(k, part, &id)
	if len(files) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": t("No file to tag.")})

		return
	}

	name := logger.JoinStrings("Retag ", filepath.Base(files[0].Location))
	if part == "entry" {
		name = logger.JoinStrings("Retag ", k.Type, " ", filepath.Base(filepath.Dir(files[0].Location)))
	}

	var file uint
	if part == "file" {
		file = files[0].ID
	}

	entry := files[0].Entry

	if err := worker.Dispatch(name, func(_ uint32, ctx context.Context) error {
		return libRetagRun(ctx, k, &entry, file)
	}, worker.QueueData); err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"queued": len(files)})
}

// libRetagRun writes the tags of an entry's files, or of one of them.
func libRetagRun(ctx context.Context, k *libKind, entry *uint, file uint) error {
	cfgp := libEntryMedia(k, entry)
	if cfgp == nil {
		return errNoMediaGroup
	}

	dbID := database.Getdatarow[uint](false, logger.JoinStrings(
		"SELECT ", localCoverFiles[k.Type][1], " FROM ", k.entryTable(), " WHERE id = ?"), entry)

	opts := utils.RetagOptions{EntryID: *entry, FileID: file, All: true}
	opts.CoverData, opts.CoverMIME = libRetagCover(ctx, k, uint64(dbID))

	retag := utils.RetagAlbumFiles
	if k.Type == "audiobook" {
		retag = utils.RetagAudiobookFiles
	}

	err := retag(ctx, cfgp, &dbID, &opts)

	// The players read the lyrics of the files again.
	files := libConvertFiles(k, "entry", new(uint64(*entry)))
	for i := range files {
		lyricsCache.Delete(logger.JoinStrings("file|", files[i].Location))
	}

	if err != nil {
		logger.Logtype("error", 0).Err(err).Uint("id", dbID).Str("type", k.Type).Msg("Library: retag failed")

		return err
	}

	logger.Logtype("info", 0).Uint("id", dbID).Str("type", k.Type).Msg("Library: retagged")

	return nil
}

// libRetagCover is the cover the Library shows (an admin's choice first) as
// JPEG or PNG, which every player can show; nil without one.
func libRetagCover(ctx context.Context, k *libKind, dbID uint64) ([]byte, string) {
	path, err := libraryCoverFile(k.Type, &dbID)
	if err != nil {
		return nil, ""
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, ""
	}

	if mime := http.DetectContentType(data); mime == "image/jpeg" || mime == "image/png" {
		return data, mime
	}

	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		return nil, ""
	}

	data, err = exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-i", path,
		"-frames:v", "1", "-c:v", "mjpeg", "-q:v", "2", "-pix_fmt", "yuvj420p", "-f", "image2pipe", "pipe:1").Output()
	if err != nil || len(data) == 0 {
		return nil, ""
	}

	return data, "image/jpeg"
}
