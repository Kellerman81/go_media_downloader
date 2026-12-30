// Package whisper talks to a self-hosted Whisper ASR webservice
// (https://github.com/ahmetoner/whisper-asr-webservice, image
// onerahmet/openai-whisper-asr-webservice) to detect the spoken language of
// an audio clip.
package whisper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/url"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Detection is the language the service heard in one clip.
type Detection struct {
	// Name is the English language name in lower case, e.g. "german".
	Name string `json:"detected_language"`
	// Code is the ISO 639-1 code, e.g. "de".
	Code       string  `json:"language_code"`
	Confidence float64 `json:"confidence"`
}

// Provider is a client for one Whisper ASR webservice instance.
type Provider struct {
	*base.BaseClient
}

// NewProvider creates a client for the service at baseURL, e.g.
// "http://192.168.1.10:9000".
func NewProvider(baseURL, userAgent string) *Provider {
	return &Provider{BaseClient: base.NewBaseClient(base.ClientConfig{
		Name:    "whisper",
		BaseURL: baseURL,
		// CPU detection takes about a second per clip; the first request after
		// a container start also loads the model.
		Timeout:          2 * time.Minute,
		RateLimitCalls:   10,
		RateLimitSeconds: 1,
		UserAgent:        userAgent,
	})}
}

// DetectLanguage sends a WAV clip and returns the language heard in it.
func (p *Provider) DetectLanguage(ctx context.Context, wav []byte) (*Detection, error) {
	var buf bytes.Buffer

	mw := multipart.NewWriter(&buf)

	fw, err := mw.CreateFormFile("audio_file", "clip.wav")
	if err != nil {
		return nil, fmt.Errorf("building whisper request: %w", err)
	}

	if _, err := fw.Write(wav); err != nil {
		return nil, fmt.Errorf("building whisper request: %w", err)
	}

	if err := mw.Close(); err != nil {
		return nil, fmt.Errorf("building whisper request: %w", err)
	}

	var det Detection

	if err := p.MakeRequestWithHeaders(ctx, "POST", "/detect-language?encode=true", &buf, &det, nil,
		map[string]string{"Content-Type": mw.FormDataContentType()}); err != nil {
		return nil, err
	}

	if det.Code == "" {
		return nil, errors.New("whisper returned no language")
	}

	return &det, nil
}

// Word is a word of a segment with its time in seconds.
type Word struct {
	Word  string  `json:"word"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// Segment is a stretch of speech (or singing) with its time in seconds.
type Segment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
	// Words: the words with their times (word_timestamps; the service's
	// openai_whisper and faster_whisper engines send them).
	Words []Word `json:"words"`
}

type transcription struct {
	Text     string    `json:"text"`
	Language string    `json:"language"`
	Segments []Segment `json:"segments"`
}

// Transcribe sends audio (any format the service's ffmpeg reads) and
// returns what was said or sung, in timed segments; language ("" detect)
// is a two-letter code.
func (p *Provider) Transcribe(
	ctx context.Context,
	audio []byte,
	name, language string,
) ([]Segment, error) {
	var buf bytes.Buffer

	mw := multipart.NewWriter(&buf)

	fw, err := mw.CreateFormFile("audio_file", name)
	if err != nil {
		return nil, fmt.Errorf("building whisper request: %w", err)
	}

	if _, err := fw.Write(audio); err != nil {
		return nil, fmt.Errorf("building whisper request: %w", err)
	}

	if err := mw.Close(); err != nil {
		return nil, fmt.Errorf("building whisper request: %w", err)
	}

	q := url.Values{
		"task":            {"transcribe"},
		"output":          {"json"},
		"encode":          {"true"},
		"word_timestamps": {"true"},
	}
	if language != "" {
		q.Set("language", language)
	}

	var res transcription

	if err := p.MakeRequestWithHeaders(
		ctx,
		"POST",
		logger.JoinStrings("/asr?", q.Encode()),
		&buf,
		&res,
		nil,
		map[string]string{"Content-Type": mw.FormDataContentType()},
	); err != nil {
		return nil, err
	}

	return res.Segments, nil
}
