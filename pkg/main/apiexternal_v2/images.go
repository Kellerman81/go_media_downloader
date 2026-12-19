package apiexternal_v2

import (
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Image paths are stored as full URLs: the metadata of a title comes from
// several providers (TMDB, TheTVDB, TVmaze), and a relative path alone
// doesn't say whose it is. Rows imported before that keep their relative
// path; ImageURL reads both.

const (
	// TMDBImageBase is the base of TMDB's image URLs, followed by the
	// size ("original", "w185", ...) and the path.
	TMDBImageBase = "https://image.tmdb.org/t/p/"
	// TVDBImageBase is the base of TheTVDB's relative image paths.
	TVDBImageBase = "https://artworks.thetvdb.com/banners/"
)

func isURL(p string) bool {
	return strings.HasPrefix(p, "https://") || strings.HasPrefix(p, "http://")
}

// TMDBImage is the full URL (original size) of a TMDB image path
// ("/x.jpg"); a full URL and "" stay as they are.
func TMDBImage(p string) string {
	if p == "" || isURL(p) {
		return p
	}

	return logger.JoinStrings(TMDBImageBase, "original/", strings.TrimPrefix(p, "/"))
}

// TVDBImage is the full URL of a TheTVDB image path ("posters/x.jpg");
// a full URL and "" stay as they are.
func TVDBImage(p string) string {
	if p == "" || isURL(p) {
		return p
	}

	return logger.JoinStrings(TVDBImageBase, strings.TrimPrefix(p, "/"))
}

// ImageURL is the URL to load a stored image from. base completes a
// relative path of older rows (TMDBImageBase+"w185", TVDBImageBase; ""
// drops it). With a TMDB base, a TMDB URL is loaded in that size instead
// of its stored one.
func ImageURL(stored, base string) string {
	if stored == "" {
		return ""
	}

	if rest, ok := strings.CutPrefix(stored, TMDBImageBase); ok {
		if size, ok := strings.CutPrefix(base, TMDBImageBase); ok && size != "" {
			if _, file, found := strings.Cut(rest, "/"); found {
				return logger.JoinStrings(TMDBImageBase, strings.TrimSuffix(size, "/"), "/", file)
			}
		}

		return stored
	}

	if isURL(stored) {
		return stored
	}

	if base == "" {
		return ""
	}

	return logger.JoinStrings(strings.TrimSuffix(base, "/"), "/", strings.TrimPrefix(stored, "/"))
}
