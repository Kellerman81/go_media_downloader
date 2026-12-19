package mediatype

import "strings"

// The library's media types: what each is in the database, how its media
// groups are named, how its files play. The Library, the player, the apps
// and the account checks decide by these instead of comparing type names.

// LibraryType describes a media type of the library.
type LibraryType struct {
	Type       string // movie, series, album, audiobook, book (the Library's)
	ConfigKind string // [[media.<kind>]]: movie, serie, music, audiobook, book
	Prefix     string // media group name prefix: movie_, serie_, music_, ...
	EntryTable string // the list entries: movies, series, albums, ...
	DbTable    string // the metadata rows: dbmovies, dbseries, ...
	FilesTable string // the files: movie_files, serie_episode_files, ...
	FilesFK    string // files column of the list entry: movie_id, serie_id, ...
	History    string // the download history
	// PlayKind is the kind of its files for the player, the play history
	// and watched state: movie, episode, track, audiobook, book.
	PlayKind string
	// Playable: the player plays its files (books are read).
	Playable bool
	// Continue: a Continue row lists what was started and not finished.
	Continue bool
	// FileOrder sorts the files of an entry (tracks and parts by number).
	FileOrder string
	Square    bool // square covers (albums, audiobooks)
	// Resolution: its files have a video resolution.
	Resolution bool
	// AgeRated: it has age ratings (certification, age_min), which the
	// accounts' age limit compares.
	AgeRated bool
	// Episodes: its entries have episodes in seasons (Next up, episode lists).
	Episodes bool
	// Numbered: its files are the numbered parts of one work (tracks, parts).
	Numbered bool
	// Audio: its files are listened to; Readable: read in the reader.
	Audio, Readable bool
}

const numberedFiles = "COALESCE(disc_number, 0), COALESCE(track_number, 0), location"

var libraryTypes = []LibraryType{
	{
		Type:       "movie",
		ConfigKind: "movie",
		Prefix:     "movie_",
		EntryTable: "movies",
		DbTable:    "dbmovies",
		FilesTable: "movie_files",
		FilesFK:    "movie_id",
		History:    "movie_histories",
		PlayKind:   "movie",
		Playable:   true,
		Continue:   true,
		FileOrder:  "location",
		Resolution: true,
		AgeRated:   true,
	},
	{
		Type:       "series",
		ConfigKind: "serie",
		Prefix:     "serie_",
		EntryTable: "series",
		DbTable:    "dbseries",
		FilesTable: "serie_episode_files",
		FilesFK:    "serie_id",
		History:    "serie_episode_histories",
		PlayKind:   "episode",
		Playable:   true,
		Continue:   true,
		FileOrder:  "location",
		Resolution: true,
		AgeRated:   true,
		Episodes:   true,
	},
	{
		Type:       "album",
		ConfigKind: "music",
		Prefix:     "music_",
		EntryTable: "albums",
		DbTable:    "dbalbums",
		FilesTable: "album_files",
		FilesFK:    "album_id",
		History:    "album_histories",
		PlayKind:   "track",
		Playable:   true,
		FileOrder:  numberedFiles,
		Square:     true,
		Numbered:   true,
		Audio:      true,
	},
	{
		Type:       "audiobook",
		ConfigKind: "audiobook",
		Prefix:     "audiobook_",
		EntryTable: "audiobooks",
		DbTable:    "dbaudiobooks",
		FilesTable: "audiobook_files",
		FilesFK:    "audiobook_id",
		History:    "audiobook_histories",
		PlayKind:   "audiobook",
		Playable:   true,
		Continue:   true,
		FileOrder:  numberedFiles,
		Square:     true,
		Numbered:   true,
		Audio:      true,
	},
	{
		Type:       "book",
		ConfigKind: "book",
		Prefix:     "book_",
		EntryTable: "books",
		DbTable:    "dbbooks",
		FilesTable: "book_files",
		FilesFK:    "book_id",
		History:    "book_histories",
		PlayKind:   "book",
		FileOrder:  "location",
		Readable:   true,
	},
	{
		Type:       "comic",
		ConfigKind: "comic",
		Prefix:     "comic_",
		EntryTable: "comics",
		DbTable:    "dbcomics",
		FilesTable: "comic_files",
		FilesFK:    "comic_id",
		History:    "comic_histories",
		PlayKind:   "comic",
		FileOrder:  "location",
		Readable:   true,
	},
}

// LibraryTypes are the library's media types in the Library's order.
func LibraryTypes() []LibraryType { return libraryTypes }

// LibraryTypeOf is a media type by its Library name (nil none).
func LibraryTypeOf(t string) *LibraryType {
	for libraryTypeIndex := range libraryTypes {
		if libraryTypes[libraryTypeIndex].Type == t {
			return &libraryTypes[libraryTypeIndex]
		}
	}

	return nil
}

// LibraryTypeOfPlayKind is the media type of a player kind ("episode":
// series; nil none).
func LibraryTypeOfPlayKind(kind string) *LibraryType {
	for libraryTypeIndex := range libraryTypes {
		if libraryTypes[libraryTypeIndex].PlayKind == kind {
			return &libraryTypes[libraryTypeIndex]
		}
	}

	return nil
}

// LibraryTypeOfConfigKind is the media type of a [[media.<kind>]] kind
// ("serie", "music"; nil none).
func LibraryTypeOfConfigKind(kind string) *LibraryType {
	for libraryTypeIndex := range libraryTypes {
		if libraryTypes[libraryTypeIndex].ConfigKind == kind {
			return &libraryTypes[libraryTypeIndex]
		}
	}

	return nil
}

// LibraryTypeOfGroup is the media type of a media group by its name
// (movie_EN; nil for other groups).
func LibraryTypeOfGroup(name string) *LibraryType {
	n := strings.ToLower(name)

	for libraryTypeIndex := range libraryTypes {
		if strings.HasPrefix(n, libraryTypes[libraryTypeIndex].Prefix) {
			return &libraryTypes[libraryTypeIndex]
		}
	}

	return nil
}

// PlayKind is the player kind of a Library type ("" none).
func PlayKind(t string) string {
	if lt := LibraryTypeOf(t); lt != nil {
		return lt.PlayKind
	}

	return ""
}
