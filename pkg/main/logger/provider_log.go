package logger

import (
	"sync"
	"sync/atomic"

	"github.com/rs/zerolog"
	"gopkg.in/natefinch/lumberjack.v2"
)

// Provider logs: every request to an outside service, in a file per kind
// of provider (logs/provider_<kind>.log): the provider, method, address
// (API keys removed), status, time taken and error. The usual logs keep
// their lines too.

// The provider log kinds.
const (
	ProviderNotification = "notification"
	ProviderMetadata     = "metadata"
	ProviderDownloader   = "downloader"
	ProviderOther        = "other"
)

// ProviderKinds are the provider log kinds.
var ProviderKinds = []string{
	ProviderNotification,
	ProviderMetadata,
	ProviderDownloader,
	ProviderOther,
}

var (
	providerLogs   sync.Map // kind -> *zerolog.Logger
	providerLogsOn atomic.Bool
)

// ProviderLogFile is the file of a provider log kind.
func ProviderLogFile(kind string) string { return "./logs/provider_" + kind + ".log" }

// Provider returns an event of the kind's provider log at the level
// ("error" for failed requests, else info); nil (nothing written) before
// InitLogger, so tests leave no log files behind.
func Provider(kind, level string) *zerolog.Event {
	if !providerLogsOn.Load() {
		return nil
	}

	l, ok := providerLogs.Load(kind)
	if !ok {
		size, count := mediaLogRotation.LogFileSize, int(mediaLogRotation.LogFileCount)
		if size == 0 {
			size = 10
		}

		if count == 0 {
			count = 5
		}

		nl := zerolog.New(&lumberjack.Logger{
			Filename:   ProviderLogFile(kind),
			MaxSize:    size, // megabytes
			MaxBackups: count,
			MaxAge:     28, // days
			Compress:   mediaLogRotation.LogCompress,
		}).With().Timestamp().Str("kind", kind).Logger()

		l, _ = providerLogs.LoadOrStore(kind, &nl)
	}

	if level == "error" {
		return l.(*zerolog.Logger).Error()
	}

	return l.(*zerolog.Logger).Info()
}
