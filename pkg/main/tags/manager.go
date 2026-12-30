package tags

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Manager provides a unified interface for reading and writing audio tags
// across multiple audio formats. It automatically dispatches operations
// to the appropriate format-specific handler based on file extension.
type Manager struct {
	mu       sync.RWMutex
	handlers map[string]TagHandler
}

// NewManager creates a new tag manager with default handlers registered
// for MP3, FLAC, and OGG formats.
func NewManager() *Manager {
	m := &Manager{
		handlers: make(map[string]TagHandler),
	}

	// Register default handlers
	m.RegisterHandler(NewMP3Handler())
	m.RegisterHandler(NewFLACHandlerWithConfig())
	m.RegisterHandler(NewOGGHandler())
	m.RegisterHandler(NewMP4Handler())

	return m
}

// NewFLACHandlerWithConfig creates a FLAC handler that uses the metaflac path from config.
func NewFLACHandlerWithConfig() *FLACHandler {
	h := &FLACHandler{}
	// Get path from config if available
	if cfg := config.GetSettingsGeneral(); cfg != nil && cfg.MetaflacPath != "" {
		h.MetaflacPath = cfg.MetaflacPath
	}

	return h
}

// RegisterHandler registers a tag handler for its supported formats.
// This can be used to add support for additional formats or override
// existing handlers.
func (m *Manager) RegisterHandler(handler TagHandler) {
	m.mu.Lock()
	defer m.mu.Unlock()

	exts := handler.SupportedFormats()
	for extIndex := range exts {
		ext := exts[extIndex]

		m.handlers[strings.ToLower(ext)] = handler
	}
}

// SupportedFormats returns a list of all supported file extensions.
func (m *Manager) SupportedFormats() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	formats := make([]string, 0, len(m.handlers))
	for ext := range m.handlers {
		formats = append(formats, ext)
	}

	return formats
}

// IsSupported checks if a file format is supported based on its extension.
func (m *Manager) IsSupported(path string) bool {
	ext := logger.FileExt(path)

	m.mu.RLock()
	defer m.mu.RUnlock()

	_, ok := m.handlers[ext]

	return ok
}

// recoverRead turns a panic in a format parser (malformed or hostile file)
// into a logged read error, so a bad file can never crash the app.
func recoverRead(path string, err *error) {
	r := recover()
	if r == nil {
		return
	}

	logger.Logtype("error", 1).
		Str("file", path).
		Str("panic", fmt.Sprint(r)).
		Msg("tags: recovered panic while reading audio file")

	if err != nil {
		*err = &ErrReadFailed{Path: path, Reason: fmt.Sprintf("parser panic: %v", r)}
	}
}

// ReadTags reads metadata tags from an audio file.
// The appropriate handler is selected based on the file extension.
func (m *Manager) ReadTags(path string) (tags *AudioTags, err error) {
	defer recoverRead(path, &err)

	ext := logger.FileExt(path)

	m.mu.RLock()

	handler, ok := m.handlers[ext]
	m.mu.RUnlock()

	if !ok {
		return nil, &ErrUnsupportedFormat{Format: ext}
	}

	tags, err = handler.ReadTags(path)
	if tags != nil {
		cleanTexts(tags)
	}

	return tags, err
}

// cleanTexts removes NUL characters from the texts of tags. Some rippers end
// values with one, and ID3v2.4 separates several values with it (joined with
// "/" like the genres). It breaks title matching, and metaflac can't be
// started with one in an argument.
func cleanTexts(tags *AudioTags) {
	texts := [...]*string{
		&tags.Title, &tags.Artist, &tags.Album, &tags.AlbumArtist, &tags.Genre,
		&tags.Comment, &tags.Composer, &tags.Conductor, &tags.Label,
		&tags.CatalogNum, &tags.ISRC, &tags.Lyrics, &tags.Copyright,
		&tags.MBRecordingID, &tags.MBReleaseID, &tags.MBReleaseGroupID,
		&tags.MBArtistID, &tags.MBAlbumArtistID, &tags.AcoustID,
	}

	for i := range texts {
		if strings.IndexByte(*texts[i], 0) < 0 {
			continue
		}

		values := strings.FieldsFunc(*texts[i], func(r rune) bool { return r == 0 })
		*texts[i] = logger.JoinStringsSep(values, "/")
	}
}

// WriteTags writes metadata tags to an audio file.
// The appropriate handler is selected based on the file extension.
func (m *Manager) WriteTags(ctx context.Context, path string, tags *AudioTags) error {
	ext := logger.FileExt(path)

	m.mu.RLock()

	handler, ok := m.handlers[ext]
	m.mu.RUnlock()

	if !ok {
		return &ErrUnsupportedFormat{Format: ext}
	}

	cleanTexts(tags)

	return handler.WriteTags(ctx, path, tags)
}

// ReadCoverData returns the embedded cover art already present in the file
// at path, if any, using ReadTagsWithCover when the format's handler
// supports it. Returns (nil, "") if the format has no cover-reading
// support or the file has no embedded cover.
//
// Writing tags needs no call to this: all writers keep an existing embedded
// cover when CoverData is empty (TestWriteTagsKeepsCover), and replace (never
// duplicate) a cover passed back.
func (m *Manager) ReadCoverData(path string) (data []byte, mime string) {
	defer recoverRead(path, nil)

	ext := logger.FileExt(path)

	m.mu.RLock()

	handler, ok := m.handlers[ext]
	m.mu.RUnlock()

	if !ok {
		return nil, ""
	}

	cr, ok := handler.(CoverTagReader)
	if !ok {
		return nil, ""
	}

	t, err := cr.ReadTagsWithCover(path)
	if err != nil || t == nil {
		return nil, ""
	}

	return t.CoverData, t.CoverMIME
}

// ReadCoverData is a convenience function that uses the default manager.
func ReadCoverData(path string) ([]byte, string) {
	return DefaultManager.ReadCoverData(path)
}

// DefaultManager is a package-level manager instance for convenience.
var DefaultManager = NewManager()

// ReadTags is a convenience function that uses the default manager.
func ReadTags(path string) (*AudioTags, error) {
	return DefaultManager.ReadTags(path)
}

// WriteTags is a convenience function that uses the default manager.
func WriteTags(ctx context.Context, path string, tags *AudioTags) error {
	return DefaultManager.WriteTags(ctx, path, tags)
}

// IsSupported is a convenience function that uses the default manager.
func IsSupported(path string) bool {
	return DefaultManager.IsSupported(path)
}

// formatPaddedNum formats a number with zero-padding based on the total.
// Width is 2 by default, 3 if total >= 100, 4 if total >= 1000.
func formatPaddedNum(num, total int) string {
	var width int

	switch {
	case total >= 1000:
		width = 4
	case total >= 100:
		width = 3
	default:
		width = 2
	}

	return fmt.Sprintf("%0*d", width, num)
}
