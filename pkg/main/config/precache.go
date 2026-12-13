package config

const (
	PrecacheCovers    = "covers"
	PrecacheGameCover = "gamecovers"
	PrecacheKaraoke   = "karaoke"
	PrecachePhotos    = "photos"
	PrecacheSubtitles = "subs"
	PrecacheSprites   = "sprites"
)

// CanPrecache reports whether a library group can produce the selected cache.
func CanPrecache(kind string, mediaType uint) bool {
	switch kind {
	case PrecacheCovers:
		switch mediaType {
		case MediaTypeMovie, MediaTypeSeries, MediaTypeMusic, MediaTypeAudiobook, MediaTypeBook, MediaTypeComic:
			return true
		}
	case PrecacheGameCover:
		return mediaType == MediaTypeGame
	case PrecacheKaraoke:
		return mediaType == MediaTypeMusic
	case PrecachePhotos:
		return mediaType == MediaTypePicture
	case PrecacheSubtitles, PrecacheSprites:
		return mediaType == MediaTypeMovie || mediaType == MediaTypeSeries
	}
	return false
}

// PrecacheGroups returns groups with at least one usable cache selection.
func PrecacheGroups() []*MediaTypeConfig {
	media := GetSettingsMediaAll()
	if media == nil {
		return nil
	}
	var groups []*MediaTypeConfig
	for _, list := range [][]MediaTypeConfig{
		media.Movies, media.Series, media.Music, media.AudioBooks, media.Books, media.Comics, media.Pictures, media.Games,
	} {
		for i := range list {
			for _, kind := range list[i].Precache {
				if CanPrecache(kind, list[i].IsType) {
					groups = append(groups, &list[i])
					break
				}
			}
		}
	}
	return groups
}
