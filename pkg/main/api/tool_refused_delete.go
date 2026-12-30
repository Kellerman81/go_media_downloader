package api

import (
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/scanner"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// Delete on the Refused Files page: the file, or its whole download folder.

// refusedDeleteList is how many files of a folder the confirmation names.
const refusedDeleteList = 15

var (
	errRefusedFolder = errors.New("its folder can't be deleted from here")
	errRefusedBusy   = errors.New("a file of it is being imported")
)

// pathBelow reports whether path is below root, not root itself.
func pathBelow(root, path string) bool {
	rel, err := filepath.Rel(root, path)

	return err == nil && rel != "." && rel != ".." &&
		!strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// longestRoot is the longest of the paths that has file below it.
func longestRoot(longest, path, file string) string {
	if path == "" {
		return longest
	}

	if root := filepath.Clean(path); len(root) > len(longest) && pathBelow(root, file) {
		return root
	}

	return longest
}

// refusedFolder is the download folder of a refused file: the one directly
// below the import path. Empty when the file lies in the import path itself,
// when a library path is nearer to it than the import path, or when the
// folder is or holds a configured path.
func refusedFolder(isType uint, file string) string {
	kind := mtKindOf(isType)
	if kind == nil {
		return ""
	}

	var importRoot, libraryRoot string

	for kindIndex := range mtKinds {
		names := mtKinds[kindIndex].configs()
		for nameIndex := range names {
			cfgp := config.GetSettingsMedia(names[nameIndex])
			if cfgp == nil {
				continue
			}

			for i := range cfgp.Data {
				if p := cfgp.Data[i].CfgPath; p != nil {
					libraryRoot = longestRoot(libraryRoot, p.Path, file)
				}
			}

			if mtKinds[kindIndex] != kind {
				continue
			}

			for i := range cfgp.DataImport {
				if p := cfgp.DataImport[i].CfgPath; p != nil {
					importRoot = longestRoot(importRoot, p.Path, file)
				}
			}
		}
	}

	if importRoot == "" || len(libraryRoot) >= len(importRoot) {
		return ""
	}

	rel, err := filepath.Rel(importRoot, file)
	if err != nil {
		return ""
	}

	first, _, below := strings.Cut(rel, string(filepath.Separator))
	if !below {
		return ""
	}

	folder := filepath.Join(importRoot, first)

	paths := config.GetSettingsPathAll()
	for i := range paths {
		if paths[i].Path == "" {
			continue
		}

		if p := filepath.Clean(paths[i].Path); p == folder || pathBelow(folder, p) {
			return ""
		}
	}

	return folder
}

// refusedImportRunningIn reports whether path, or a file below it, is being
// imported from the page.
func refusedImportRunningIn(path string) bool {
	refusedImportsMu.Lock()
	defer refusedImportsMu.Unlock()

	return slices.ContainsFunc(refusedImports, func(r *refusedImport) bool {
		return !r.finished && (r.file == path || pathBelow(path, r.file))
	})
}

// refusedListed reads type and file of a request, if the page lists it: no
// other path can be deleted.
func refusedListed(typeValue, file string) (uint, bool) {
	id, err := strconv.ParseUint(typeValue, 10, 32)
	if err != nil || !slices.ContainsFunc(refusedTypes, func(t refusedType) bool { return t.isType == uint(id) }) {
		return 0, false
	}

	return uint(id), slices.ContainsFunc(refusedFiles(uint(id)), func(f refusedFile) bool {
		return f.Filepath == file
	})
}

// HandleRefusedFilesDelete deletes a refused file or its download folder
// (POST /admin/refused-files/delete: type, file, and folder as the
// confirmation showed it to delete all of it).
func HandleRefusedFilesDelete(c *gin.Context) {
	file := c.PostForm("file")

	deleted, err := deleteRefused(c)
	if err != nil {
		c.Redirect(
			http.StatusSeeOther,
			logger.JoinStrings(refusedFilesURL, "?error=", url.QueryEscape(logger.JoinStrings(
				filepath.Base(file), " was not deleted: ", err.Error(),
			))),
		)

		return
	}

	c.Redirect(
		http.StatusSeeOther,
		logger.JoinStrings(refusedFilesURL, "?deleted=", url.QueryEscape(deleted)),
	)
}

func deleteRefused(c *gin.Context) (string, error) {
	file, folder := c.PostForm("file"), c.PostForm("folder")

	isType, ok := refusedListed(c.PostForm("type"), file)
	if !ok {
		return "", errRefusedGone
	}

	own := refusedFolder(isType, file)
	target := file

	if folder != "" {
		if folder != own {
			return "", errRefusedFolder
		}

		target = folder
	}

	if refusedImportRunningIn(target) {
		return "", errRefusedBusy
	}

	logger.Logtype("info", 0).
		Str(logger.StrFile, target).
		Str("user", accName(accessOf(c))).
		Bool("folder", folder != "").
		Msg("delete of a refused file")

	if folder != "" {
		if err := os.RemoveAll(folder); err != nil {
			return "", err
		}
	} else {
		if _, err := scanner.RemoveFile(file); err != nil {
			return "", err
		}

		// Folders the file leaves empty go too (Remove refuses others).
		for dir := filepath.Dir(file); own != "" && (dir == own || pathBelow(own, dir)); dir = filepath.Dir(dir) {
			if os.Remove(dir) != nil {
				break
			}
		}
	}

	for i := range refusedTypes {
		database.RemoveUnmatchedUnder(refusedTypes[i].isType, target)
	}

	return target, nil
}

// HandleRefusedFilesDeleteForm is the confirmation of a row's Delete button:
// what would go (/admin/refused-files/delete?type=&file=).
func HandleRefusedFilesDeleteForm(c *gin.Context) {
	file := c.Query("file")

	c.Header("Content-Type", "text/html; charset=utf-8")

	isType, ok := refusedListed(c.Query("type"), file)
	if !ok {
		c.String(http.StatusOK, renderAlert("The file is not on the list any more: reload the page.", "warning"))

		return
	}

	csrf := getCSRFToken(c)
	parts := []gomponents.Node{refusedDeleteButton(isType, file, "", csrf, logger.JoinStrings(
		"Delete the file (", refusedSize(file), ")",
	))}

	if folder := refusedFolder(isType, file); folder != "" {
		files, total, bytes := refusedFolderFiles(folder)

		items := make([]gomponents.Node, 0, len(files)+1)
		for i := range files {
			items = append(items, html.Li(html.Class("text-break"), gomponents.Text(files[i])))
		}

		if total > len(files) {
			items = append(items, html.Li(gomponents.Textf("and %d more", total-len(files))))
		}

		parts = append(parts,
			html.Div(html.Class("small mt-3"),
				gomponents.Text("Or everything in "),
				html.Code(html.Class("text-break"), gomponents.Text(folder)),
				gomponents.Text(":"),
			),
			html.Ul(html.Class("small mb-2"), gomponents.Group(items)),
			refusedDeleteButton(isType, file, folder, csrf, logger.JoinStrings(
				"Delete the full folder (", strconv.Itoa(total), mtIf(total == 1, " file, "),
				mtIf(total != 1, " files, "), formatFileSize(bytes), ")",
			)),
		)
	} else {
		parts = append(parts, html.Div(html.Class("small text-muted mt-2"), gomponents.Text(
			"There is no download folder of its own to delete.",
		)))
	}

	c.String(http.StatusOK, renderComponentToString(html.Div(
		html.Class("border border-danger rounded p-2 mt-1"),
		html.Div(
			html.Class("d-flex justify-content-between mb-2"),
			html.Strong(html.Class("small text-danger"), gomponents.Text("Delete for good? This can't be undone.")),
			html.Button(
				html.Type("button"),
				html.Class("btn-close"),
				html.Aria("label", "Cancel"),
				gomponents.Attr("onclick", "this.parentNode.parentNode.remove()"),
			),
		),
		gomponents.Group(parts),
	)))
}

func refusedSize(file string) string {
	st, err := os.Stat(file)
	if err != nil {
		return "?"
	}

	return formatFileSize(st.Size())
}

// refusedFolderFiles are the first files below folder, how many there are
// and their size.
func refusedFolderFiles(folder string) (files []string, total int, bytes int64) {
	_ = filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil //nolint:nilerr // an unreadable folder isn't counted
		}

		if total++; len(files) < refusedDeleteList {
			if rel, err := filepath.Rel(folder, path); err == nil {
				files = append(files, rel)
			}
		}

		if info, err := d.Info(); err == nil {
			bytes += info.Size()
		}

		return nil
	})

	return files, total, bytes
}

func refusedDeleteButton(isType uint, file, folder, csrf, label string) gomponents.Node {
	return html.Form(
		html.Method("post"),
		html.Action(refusedFilesURL+"/delete"),
		html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(csrf)),
		html.Input(html.Type("hidden"), html.Name("type"), html.Value(strconv.FormatUint(uint64(isType), 10))),
		html.Input(html.Type("hidden"), html.Name("file"), html.Value(file)),
		html.Input(html.Type("hidden"), html.Name("folder"), html.Value(folder)),
		html.Button(
			html.Type("submit"),
			html.Class("btn btn-sm btn-danger"),
			html.I(html.Class("fa-solid fa-trash me-1")),
			gomponents.Text(label),
		),
	)
}

// refusedDeleteOpen is the row's Delete button: it loads the confirmation
// into the element with the id.
func refusedDeleteOpen(isType uint, file, target string) gomponents.Node {
	return html.Button(
		html.Type("button"),
		html.Class("btn btn-sm btn-outline-danger text-nowrap mt-1"),
		hx.Get(logger.JoinStrings(
			refusedFilesURL, "/delete?type=", strconv.FormatUint(uint64(isType), 10),
			"&file=", url.QueryEscape(file),
		)),
		hx.Target(logger.JoinStrings("#", target)),
		hx.Swap("innerHTML"),
		html.I(html.Class("fa-solid fa-trash me-1")),
		gomponents.Text("Delete…"),
	)
}
