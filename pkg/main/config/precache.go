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
		case MediaTypeMovie,
			MediaTypeSeries,
			MediaTypeMusic,
			MediaTypeAudiobook,
			MediaTypeBook,
			MediaTypeComic:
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

	listList := [][]MediaTypeConfig{
		media.Movies,
		media.Series,
		media.Music,
		media.AudioBooks,
		media.Books,
		media.Comics,
		media.Pictures,
		media.Games,
	}
	for listIndex2 := range listList {
		for listIndex := range listList[listIndex2] {
			kinds := listList[listIndex2][listIndex].Precache
			for kindIndex := range kinds {
				kind := kinds[kindIndex]
				if CanPrecache(kind, listList[listIndex2][listIndex].IsType) {
					groups = append(groups, &listList[listIndex2][listIndex])
					break
				}
			}
		}
	}

	return groups
}
