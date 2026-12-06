package logger

import (
	"sync"

	"github.com/rs/zerolog"
	"gopkg.in/natefinch/lumberjack.v2"
)

// Media logs: errors of playing and viewing media - streaming and
// converting in the player, photos, the book and comic reader, games - each
// area in a file of its own (logs/media_<area>.log), with the path of the
// file, to look into later. The usual logs keep their lines too.

// The media log areas.
const (
	MediaPlayer = "player"
	MediaPhotos = "photos"
	MediaBooks  = "books"
	MediaGames  = "games"
)

// MediaAreas are the media log areas.
var MediaAreas = []string{MediaPlayer, MediaPhotos, MediaBooks, MediaGames}

var (
	mediaLogRotation Config
	mediaLogs        sync.Map // area -> *zerolog.Logger
)

// MediaLogFile is the file of a media log area.
func MediaLogFile(area string) string { return "./logs/media_" + area + ".log" }

// Media returns an error event of the area's media log.
func Media(area string) *zerolog.Event {
	if l, ok := mediaLogs.Load(area); ok {
		return l.(*zerolog.Logger).Error()
	}

	size, count := mediaLogRotation.LogFileSize, int(mediaLogRotation.LogFileCount)
	if size == 0 {
		size = 10
	}

	if count == 0 {
		count = 5
	}

	l := zerolog.New(&lumberjack.Logger{
		Filename:   MediaLogFile(area),
		MaxSize:    size, // megabytes
		MaxBackups: count,
		MaxAge:     28, // days
		Compress:   mediaLogRotation.LogCompress,
	}).With().Timestamp().Str("area", area).Logger()

	actual, _ := mediaLogs.LoadOrStore(area, &l)

	return actual.(*zerolog.Logger).Error()
}
