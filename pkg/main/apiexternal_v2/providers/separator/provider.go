// Package separator asks a stem-separation service (an AI model such as
// Demucs or the UVR models behind a small HTTP wrapper) for the
// instrumental of a song, for the player's karaoke mode.
//
// The service is called with one request: POST <url> as multipart form
// data with the song in the field "file"; it answers 200 with the
// instrumental (vocals removed) as the body, in any audio format ffmpeg
// reads (WAV, FLAC, MP3, ...).
package separator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Timeout of one separation: on a CPU a song takes minutes.
const Timeout = 20 * time.Minute

var client = &http.Client{Timeout: Timeout}

// Instrumental sends the song at path to the service and writes its answer
// to dest (through a temporary file, so dest is complete or absent).
func Instrumental(ctx context.Context, serviceURL, path, dest string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)

	go func() {
		fw, err := mw.CreateFormFile("file", filepath.Base(path))
		if err == nil {
			_, err = io.Copy(fw, f)
		}

		if err == nil {
			err = mw.Close()
		}

		pw.CloseWithError(err)
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, serviceURL, pr)
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return fmt.Errorf("separation service: HTTP %d: %s", resp.StatusCode, msg)
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(dest), ".part-*")
	if err != nil {
		return err
	}

	n, err := io.Copy(tmp, resp.Body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}

	if err == nil && n < 1024 {
		err = errors.New("separation service: answer too small to be audio")
	}

	if err != nil {
		os.Remove(tmp.Name())

		return err
	}

	return os.Rename(tmp.Name(), dest)
}
