package providers

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// After an import the media servers of [general] scan the new files
// (refresh_media_servers): the folders of all files imported within
// refreshDelay go out together.

// refreshDelay collects the imports of a job run into one refresh.
var refreshDelay = time.Minute

var refreshQueue = struct {
	sync.Mutex
	folders map[string]uint // folder -> media type
	timer   *time.Timer
}{folders: make(map[string]uint)}

// plexSectionTypes are the Plex section types of a media type.
var plexSectionTypes = map[uint]string{
	config.MediaTypeMovie:     "movie",
	config.MediaTypeSeries:    "show",
	config.MediaTypeMusic:     "artist",
	config.MediaTypeAudiobook: "artist",
}

// MediaImported queues the folder of an imported file (or album folder)
// for the media servers' refresh.
func MediaImported(cfgp *config.MediaTypeConfig, path string) {
	g := config.GetSettingsGeneral()
	if g == nil || !g.RefreshMediaServers || cfgp == nil || path == "" {
		return
	}

	folder := path
	if filepath.Ext(path) != "" {
		folder = filepath.Dir(path)
	}

	refreshQueue.Lock()
	defer refreshQueue.Unlock()

	refreshQueue.folders[folder] = cfgp.IsType
	if refreshQueue.timer == nil {
		refreshQueue.timer = time.AfterFunc(
			refreshDelay,
			func() { refreshMediaServers(context.Background()) },
		)
	}
}

// refreshMediaServers sends the queued folders to the configured servers.
func refreshMediaServers(ctx context.Context) {
	refreshQueue.Lock()

	folders := refreshQueue.folders

	refreshQueue.folders = make(map[string]uint)
	refreshQueue.timer = nil
	refreshQueue.Unlock()

	g := config.GetSettingsGeneral()
	if g == nil || len(folders) == 0 {
		return
	}

	if p := GetPlex(); p != nil && g.PlexServerURL != "" && g.PlexToken != "" {
		refreshPlex(
			ctx,
			g.PlexServerURL,
			g.PlexToken,
			mapFolders(folders, serverPathMap(g.PlexPathMap, g)),
		)
	}

	j := GetJellyfin()
	if j == nil {
		return
	}

	items := []struct {
		url, token string
		pathMap    []string
	}{
		{g.JellyfinServerURL, g.JellyfinToken, serverPathMap(g.JellyfinPathMap, g)},
		{g.EmbyServerURL, g.EmbyToken, serverPathMap(g.EmbyPathMap, g)},
	}
	for itemIndex := range items {
		s := items[itemIndex]
		if s.url == "" || s.token == "" {
			continue
		}

		mapped := mapFolders(folders, s.pathMap)

		paths := make([]string, 0, len(mapped))
		for f := range mapped {
			paths = append(paths, f)
		}

		slices.Sort(paths)

		if err := j.MediaUpdated(ctx, s.url, s.token, paths); err != nil {
			logger.Logtype("warn", 0).Err(err).Str("server", s.url).Msg("media server refresh")
		} else {
			logger.Logtype("info", 0).
				Str("server", s.url).
				Int("folders", len(paths)).
				Msg("media server refresh")
		}
	}
}

// serverPathMap is a server's own path map, else media_server_path_map.
func serverPathMap(own []string, g *config.GeneralConfig) []string {
	if len(own) > 0 {
		return own
	}

	return g.MediaServerPathMap
}

// mapFolders maps the queued folders to a server's paths.
func mapFolders(folders map[string]uint, pathMap []string) map[string]uint {
	mapped := make(map[string]uint, len(folders))
	for f, t := range folders {
		mapped[MapPathPrefix(pathMap, f)] = t
	}

	return mapped
}

// refreshPlex scans, per folder, the Plex section holding it (only that
// folder); a folder no section holds scans every section of its type.
func refreshPlex(ctx context.Context, serverURL, token string, folders map[string]uint) {
	p := GetPlex()

	sections, err := p.Sections(ctx, serverURL, token)
	if err != nil {
		logger.Logtype("warn", 0).Err(err).Msg("Plex refresh: sections")

		return
	}

	done := make(map[string]bool)

	for folder, isType := range folders {
		key := ""

		for sectionIndex2 := range sections {
			s := sections[sectionIndex2]
			roots := s.Paths

			for rootIndex := range roots {
				root := roots[rootIndex]
				if pathWithin(folder, root) {
					key = s.Key
				}
			}
		}

		if key != "" {
			if err := p.RefreshSection(ctx, serverURL, token, key, folder); err != nil {
				logger.Logtype("warn", 0).Err(err).Str("folder", folder).Msg("Plex refresh")
			}

			continue
		}

		for sectionIndex := range sections {
			s := sections[sectionIndex]
			if s.Type != plexSectionTypes[isType] || done[s.Key] {
				continue
			}

			done[s.Key] = true

			if err := p.RefreshSection(ctx, serverURL, token, s.Key, ""); err != nil {
				logger.Logtype("warn", 0).Err(err).Str("section", s.Key).Msg("Plex refresh")
			}
		}
	}

	logger.Logtype("info", 0).Int("folders", len(folders)).Msg("Plex refresh")
}

// MapPathPrefix applies a path map ("app=target" prefixes, the longest
// matching one: media_server_path_map, an export's path_map) to a path.
func MapPathPrefix(entries []string, path string) string {
	best, to := "", ""

	for entryIndex := range entries {
		e := entries[entryIndex]
		from, target, ok := strings.Cut(e, "=")

		from, target = strings.TrimRight(
			strings.TrimSpace(from),
			"/\\",
		), strings.TrimRight(
			strings.TrimSpace(target),
			"/\\",
		)

		if ok && from != "" && len(from) > len(best) && pathWithin(path, from) {
			best, to = from, target
		}
	}

	if best == "" {
		return path
	}

	return logger.JoinStrings(to, path[len(best):])
}

// pathWithin reports whether path is root or below it.
func pathWithin(path, root string) bool {
	root = strings.TrimRight(root, "/\\")

	return path == root || strings.HasPrefix(path, logger.JoinStrings(root, "/")) ||
		strings.HasPrefix(path, logger.JoinStrings(root, "\\"))
}
