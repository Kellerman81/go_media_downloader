package games

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// NamingData is what a game group's naming template sees: {{.Game.Title}}
// ({{.Game.Year}}) names an imported game "Super Metroid (1994)".
type NamingData struct {
	Game NamingGame
}

// NamingGame are the fields of an imported game.
type NamingGame struct {
	Title       string // the wanted game's title (IGDB)
	Year        int
	System      string // system id: snes, dos, psx
	SystemTitle string // the system's name: Super Nintendo
	Region      string // from the release name: USA, Europe
	Release     string // the downloaded release's name
}

// fileNameReplacer drops the characters file systems don't take.
var fileNameReplacer = strings.NewReplacer(
	"/",
	"-",
	"\\",
	"-",
	":",
	" -",
	"?",
	"",
	"*",
	"",
	"\"",
	"'",
	"<",
	"",
	">",
	"",
	"|",
	"-",
)

// gameFileName is the name (without extension) an imported game gets: the
// group's naming template, else Title (Year).
func gameFileName(g *config.MediaTypeConfig, w *database.GameWanted) string {
	name := w.Title
	if w.Year > 0 {
		name = logger.JoinStrings(name, " (", strconv.Itoa(w.Year), ")")
	}

	if g != nil && strings.TrimSpace(g.Naming) != "" {
		data := NamingData{Game: NamingGame{
			Title:       w.Title,
			Year:        w.Year,
			System:      w.System,
			SystemTitle: SystemByID(w.System).Title,
			Region:      ParseName(w.ReleaseTitle).Region,
			Release:     w.ReleaseTitle,
		}}

		if failed, out, _ := logger.ParseStringTemplate(
			g.Naming,
			&data,
		); !failed &&
			strings.TrimSpace(out) != "" {
			name = out
		}
	}

	// The replacer turns a slash of the title ("Fate/Grand Order") into a
	// dash; filepath.Base first would cut the title at it.
	return strings.TrimSpace(fileNameReplacer.Replace(name))
}

// TestNaming renders a games naming template with a sample game (the naming
// tools).
func TestNaming(template string) (string, error) {
	data := NamingData{Game: NamingGame{
		Title:       "Super Metroid",
		Year:        1994,
		System:      "snes",
		SystemTitle: SystemByID("snes").Title,
		Region:      "USA",
		Release:     "Super.Metroid.USA.SNES-GoodSet",
	}}

	_, out, err := logger.ParseStringTemplate(template, &data)

	return out, err
}

// ImportTarget is where the import puts a downloaded file of a wanted game
// (the naming test): the system's folder of the group and the file's name
// after the naming rules. A PC game that isn't a zip is packed as one.
func ImportTarget(g *config.MediaTypeConfig, w *database.GameWanted, file string) (string, error) {
	dest, err := targetDir(g, w.System)
	if err != nil {
		return "", err
	}

	ext := strings.ToLower(filepath.Ext(file))

	switch {
	case (w.System == "windows" || w.System == "dos") && ext != ".zip":
		return filepath.Join(dest, logger.JoinStrings(gameFileName(g, w), ".zip")), nil
	case strings.TrimSpace(g.Naming) != "":
		return filepath.Join(dest, logger.JoinStrings(gameFileName(g, w), ext)), nil
	}

	return filepath.Join(dest, filepath.Base(file)), nil
}
