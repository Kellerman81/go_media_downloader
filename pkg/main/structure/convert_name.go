package structure

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
)

// ConvertedVideo is a movie or episode file of the library after a
// conversion (the Library's convert action).
type ConvertedVideo struct {
	Path     string // the converted file
	Listname string // the list of the movie or series
	Rootpath string // the movie's or series' folder
	Series   bool
	// SerieID, DbserieID: the series of an episode file.
	SerieID, DbserieID uint
	// DbID: the dbmovies ID of a movie, the serie_episodes ID of an episode.
	DbID uint
}

// NameConvertedVideo probes a converted movie or episode file and returns
// the file name the media group's naming template gives it (without the
// folder and the extension), with the parse info for its file row; the
// caller closes it. The folder part of the template is left out: the file
// stays where it is.
func NameConvertedVideo(
	ctx context.Context,
	cfgp *config.MediaTypeConfig,
	v *ConvertedVideo,
) (string, *database.ParseInfo, error) {
	if len(cfgp.DataImport) == 0 || len(cfgp.Data) == 0 {
		return "", nil, errors.New("the media group has no data or data_import path")
	}

	s := NewStructure(
		cfgp,
		cfgp.DataImport[0].TemplatePath,
		cfgp.Data[0].TemplatePath,
		false,
		false,
		0,
	)
	if s == nil {
		return "", nil, errors.New("the media group's paths can't organize")
	}

	defer s.Close()

	m := parser_v2.ParseFile(v.Path, true, true, cfgp, cfgp.GetMediaListsEntryListID(v.Listname))
	if m == nil {
		return "", nil, errors.New("the file name could not be parsed")
	}

	if m.ListID < 0 || m.ListID >= len(cfgp.Lists) {
		m.Close()

		return "", nil, errors.New("the list isn't in the media group")
	}

	quality := cfgp.Lists[m.ListID].CfgQuality
	parser.GetPriorityMapQual(m, cfgp, quality, true, true)

	m.File = v.Path
	if err := parser.ParseVideoFile(ctx, m, quality); err != nil {
		m.Close()

		return "", nil, err
	}

	dbid := v.DbID
	if v.Series {
		// The episodes of the file ({{range .Episodes}}); the file row's
		// episode is the first.
		m.SerieID, m.DbserieID = v.SerieID, v.DbserieID
		if err := m.Getepisodestoimport(); err != nil || len(m.Episodes) == 0 {
			m.Close()

			return "", nil, errors.New("the file name names no episode of the series")
		}

		dbid = m.Episodes[0].Num1
	}

	o := Organizerdata{
		MediaFile: v.Path,
		Folder:    filepath.Dir(v.Path),
		Rootpath:  v.Rootpath,
		Listid:    m.ListID,
	}

	s.GenerateNamingTemplate(&o, m, &dbid)

	if o.Filename == "" {
		m.Close()

		return "", nil, errors.New("the naming template gave no name")
	}

	return o.Filename, m, nil
}
