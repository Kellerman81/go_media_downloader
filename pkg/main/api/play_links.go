package api

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// playLibraryLink is where a played file is in the Library ("" not
// there): its group's grid with the entry's details open (#movie/12); a
// game: its collection searched by its title.
func playLibraryLink(kind string, fileID *uint) string {
	if kind == "game" {
		var group, title string

		database.GetdatarowArgs(
			"SELECT media_group, title FROM games WHERE id = ?",
			fileID,
			&group,
			&title,
		)

		if group == "" {
			return ""
		}

		return logger.JoinStrings(
			"/games?group=",
			url.QueryEscape(group),
			"&q=",
			url.QueryEscape(title),
		)
	}

	return libFileLink(libKindByType(playLibKinds[kind]), fileID)
}

// libEntryLink is the Library page of an entry of the kind in a list ("" a
// list of no media group).
func libEntryLink(k *libKind, entry uint, listname string) string {
	cfg := mediaConfigOfList(listname)
	if k == nil || entry == 0 || cfg == nil {
		return ""
	}

	return logger.JoinStrings(
		"/library?group=",
		url.QueryEscape(cfg.NamePrefix),
		"#",
		k.Type,
		"/",
		strconv.FormatUint(uint64(entry), 10),
	)
}

// libFileLink is the Library page of the entry a file of the kind belongs
// to ("" not there).
func libFileLink(k *libKind, fileID *uint) string {
	if k == nil {
		return ""
	}

	var (
		entry    uint
		listname string
	)

	database.GetdatarowArgs(logger.JoinStrings(
		"SELECT e.id, e.listname FROM ",
		k.entryTable(),
		" e INNER JOIN ",
		k.Files,
		" f ON f.",
		k.FilesFK,
		" = e.id WHERE f.id = ?",
	), fileID, &entry, &listname)

	return libEntryLink(k, entry, listname)
}

// playTitleLink is a played title, a link to the Library when it is there.
func playTitleLink(kind string, fileID uint, title string) gomponents.Node {
	return playTitleLinkOf(playLibraryLink(kind, new(fileID)), title)
}

// playTitleLinkOf is a title, a link when href is set.
func playTitleLinkOf(href, title string) gomponents.Node {
	if href != "" {
		return html.A(
			html.Href(href),
			html.Class("text-decoration-none"),
			gomponents.Text(orDash(title)),
		)
	}

	return gomponents.Text(orDash(title))
}

// groupDisplayName is the name the end-user pages show for a media group
// (movie_EN; display_name, else the name).
func groupDisplayName(name string) string {
	if cfg := config.GetSettingsMedia(
		name,
	); cfg != nil &&
		strings.TrimSpace(cfg.DisplayName) != "" {
		return strings.TrimSpace(cfg.DisplayName)
	}

	return name
}

// collectionDisplayName is it for a picture or game group (by its name
// without prefix).
func collectionDisplayName(cfg *config.MediaTypeConfig, name string) string {
	if cfg != nil && strings.TrimSpace(cfg.DisplayName) != "" {
		return strings.TrimSpace(cfg.DisplayName)
	}

	return name
}
