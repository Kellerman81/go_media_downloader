package utils

import (
	"context"
	"path/filepath"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/comics"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/mtstrings"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser"
	"github.com/Kellerman81/go_media_downloader/pkg/main/structure"
)

func init() {
	comics.RegisterRefresh(refreshComicsWrapper)
}

// refreshComicsWrapper looks the series of a group's comics (dbcomic ids)
// up again on Comic Vine and AniList.
func refreshComicsWrapper(ctx context.Context, _ *config.MediaTypeConfig, data any) error {
	ids, ok := data.([]uint)
	if !ok || len(ids) == 0 {
		return nil
	}

	logger.Logtype("info", 1).Int("comics", len(ids)).Msg("Refresh Comics")

	return importfeed.RefreshComics(ctx, ids)
}

// jobImportParseComic stores a comic file found by a scan: the file row of
// its entry, missing and quality reached updated.
func jobImportParseComic(
	m *database.ParseInfo,
	pathv *string,
	cfgp *config.MediaTypeConfig,
	list *config.MediaListsConfig,
) error {
	if m == nil {
		return logger.ErrNotFound
	}

	if list == nil || list.CfgQuality == nil {
		return logger.ErrListnameEmpty
	}

	if m.ComicID == 0 && m.DbcomicID != 0 {
		database.Scanrowsdyn(
			false,
			"select id from comics where dbcomic_id = ? and listname = ? COLLATE NOCASE",
			&m.ComicID,
			&m.DbcomicID,
			&list.Name,
		)
	}

	if m.ComicID == 0 {
		m.TempTitle = *pathv
		m.AddUnmatched(cfgp, &list.Name, logger.ErrNotFoundComic)

		return logger.ErrNotFoundComic
	}

	parser.GetPriorityMapQual(m, cfgp, list.CfgQuality, true, false)

	m.File = *pathv

	reached := 0
	if parser.ComparablePriority(m, cfgp) >= list.CfgQuality.CutoffPriority {
		reached = 1
	}

	basefile, extfile := filepath.Base(*pathv), filepath.Ext(*pathv)
	qualityProfileName := list.CfgQuality.Name

	if database.Getdatarow[string](
		false,
		mtstrings.GetStringsMap(cfgp.IsType, "SelectRootpath"),
		&m.ComicID,
	) == "" {
		structure.UpdateRootpath(*pathv, "comics", &m.ComicID, cfgp)
	}

	database.ExecN(mtstrings.GetStringsMap(cfgp.IsType, "InsertFile"),
		pathv, &basefile, &extfile, &qualityProfileName, &m.ComicID, &m.DbcomicID)
	database.ExecN(mtstrings.GetStringsMap(cfgp.IsType, "UpdateMissingByID"), &m.ComicID)
	database.ExecN(
		mtstrings.GetStringsMap(cfgp.IsType, "UpdateQualityReachedByID"),
		&reached,
		&m.ComicID,
	)
	database.ExecN(mtstrings.GetStringsMap(cfgp.IsType, "DeleteUnmatchedByPath"), pathv)

	if config.GetSettingsGeneral().UseMediaCache || config.GetSettingsGeneral().UseFileCache {
		database.SlicesCacheContainsDelete(logger.CacheUnmatchedComic, *pathv)
		database.AppendCache(logger.CacheFilesComic, *pathv)
	}

	return nil
}
