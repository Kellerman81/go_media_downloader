package api

import "github.com/Kellerman81/go_media_downloader/pkg/main/mediatype"

// The Library's per-type maps, built from mediatype.LibraryTypes: the
// facts of a media type (tables, play kind, file order, ...) are kept there.

// typeMap maps the media types by key and value of each (skip: false).
func typeMap(f func(lt *mediatype.LibraryType) (key, value string, ok bool)) map[string]string {
	out := make(map[string]string)

	lts := mediatype.LibraryTypes()
	for ltIndex := range lts {
		lt := lts[ltIndex]
		if k, v, ok := f(&lt); ok {
			out[k] = v
		}
	}

	return out
}

var (
	// watchKinds are the player kinds whose files make a list entry watched.
	watchKinds = typeMap(func(lt *mediatype.LibraryType) (string, string, bool) {
		return lt.Type, lt.PlayKind, lt.PlayKind != ""
	})

	// continueKinds are the player kinds a group's Continue row shows.
	continueKinds = typeMap(func(lt *mediatype.LibraryType) (string, string, bool) {
		return lt.Type, lt.PlayKind, lt.Continue
	})

	// libPlayKinds maps library types to player kinds (books have no player).
	libPlayKinds = typeMap(func(lt *mediatype.LibraryType) (string, string, bool) {
		return lt.Type, lt.PlayKind, lt.Playable
	})

	// playEntryTypes are the Library entry types of the player's file kinds.
	playEntryTypes = typeMap(func(lt *mediatype.LibraryType) (string, string, bool) {
		return lt.PlayKind, lt.Type, lt.Playable
	})

	// playLibKinds are the media kinds of the player's (and reader's) file kinds.
	playLibKinds = typeMap(func(lt *mediatype.LibraryType) (string, string, bool) {
		return lt.PlayKind, lt.Type, lt.PlayKind != ""
	})

	// libFileOrder sorts the files of an entry: tracks and parts by disc and number.
	libFileOrder = typeMap(func(lt *mediatype.LibraryType) (string, string, bool) {
		return lt.Type, lt.FileOrder, true
	})

	// requestConfigPrefix is the media config name prefix of a request kind.
	requestConfigPrefix = typeMap(func(lt *mediatype.LibraryType) (string, string, bool) {
		return lt.Type, lt.ConfigKind, true
	})

	// metadataSearchPrefixes are the media config name prefixes of the Add
	// Media types (music for albums).
	metadataSearchPrefixes = typeMap(func(lt *mediatype.LibraryType) (string, string, bool) {
		if lt.Type == "album" {
			return "music", lt.Prefix, true
		}

		return lt.Type, lt.Prefix, true
	})
)

// The tables and traits of the Library kinds come from their media type.
func init() {
	for libKindIndex := range libKinds {
		k := &libKinds[libKindIndex]

		lt := mediatype.LibraryTypeOf(k.Type)
		if lt == nil {
			continue
		}

		k.Prefix, k.DbTable, k.Files, k.FilesFK, k.History = lt.Prefix, lt.DbTable, lt.FilesTable, lt.FilesFK, lt.History
		k.Square, k.Resolution, k.Media = lt.Square, lt.Resolution, lt

		if lt.AgeRated {
			k.Age = "d.age_min"
		}
	}
}
