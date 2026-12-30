// Package immichml talks to the machine-learning container of Immich
// (ghcr.io/immich-app/immich-machine-learning, port 3003): CLIP embeddings
// of pictures and words (to tag what a picture shows), and the faces in a
// picture with their embeddings (to group them into persons).
//
// The service has one endpoint: POST /predict with multipart form data, the
// field "entries" naming the tasks and models (JSON) and either "image"
// (the picture) or "text".
package immichml

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Models the tasks use: Immich's defaults, which its container downloads on
// first use.
const (
	ClipModel = "ViT-B-32__openai"
	FaceModel = "buffalo_l"
)

// Client is a client of one service.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// New returns a client for the service at baseURL ("http://host:3003").
func New(baseURL string) *Client {
	// The first request after a container start loads the models.
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTP:    &http.Client{Timeout: 3 * time.Minute},
	}
}

// Face is a face found in a picture: its box in pixels of the sent picture.
type Face struct {
	X1, Y1, X2, Y2 float64
	Score          float64
	Embedding      []float32
}

// Result is what /predict answered.
type Result struct {
	Clip   []float32
	Faces  []Face
	Width  int
	Height int
}

type faceJSON struct {
	BoundingBox faceJSONBoundingBox `json:"boundingBox"`
	Embedding   json.RawMessage     `json:"embedding"`
	Score       float64             `json:"score"`
}

// faceJSONBoundingBox is the BoundingBox part of faceJSON.
type faceJSONBoundingBox struct {
	X1 float64 `json:"x1"`
	Y1 float64 `json:"y1"`
	X2 float64 `json:"x2"`
	Y2 float64 `json:"y2"`
}

// vector reads an embedding: a JSON array, or (newer versions) a string
// holding one.
func vector(raw json.RawMessage) ([]float32, error) {
	if len(raw) == 0 {
		return nil, nil
	}

	if raw[0] == '"' {
		var s string

		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}

		raw = json.RawMessage(s)
	}

	var v []float32

	return v, json.Unmarshal(raw, &v)
}

func (c *Client) predict(
	ctx context.Context,
	entries any,
	field, name string,
	data []byte,
) (*Result, error) {
	var buf bytes.Buffer

	mw := multipart.NewWriter(&buf)

	e, err := json.Marshal(entries)
	if err != nil {
		return nil, err
	}

	if err := mw.WriteField("entries", string(e)); err != nil {
		return nil, err
	}

	if field == "text" {
		err = mw.WriteField("text", string(data))
	} else {
		var fw io.Writer

		if fw, err = mw.CreateFormFile(field, name); err == nil {
			_, err = fw.Write(data)
		}
	}

	if err != nil {
		return nil, err
	}

	if err := mw.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		logger.JoinStrings(c.BaseURL, "/predict"),
		&buf,
	)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"immich ml: HTTP %d: %s",
			resp.StatusCode,
			strings.TrimSpace(string(body[:min(len(body), 300)])),
		)
	}

	var raw struct {
		Clip   json.RawMessage `json:"clip"`
		Faces  []faceJSON      `json:"facial-recognition"`
		Width  int             `json:"imageWidth"`
		Height int             `json:"imageHeight"`
	}

	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("immich ml: %w", err)
	}

	res := &Result{Width: raw.Width, Height: raw.Height}
	if res.Clip, err = vector(raw.Clip); err != nil {
		return nil, fmt.Errorf("immich ml clip: %w", err)
	}

	items := raw.Faces
	for itemIndex := range items {
		f := items[itemIndex]

		emb, err := vector(f.Embedding)
		if err != nil {
			return nil, fmt.Errorf("immich ml face: %w", err)
		}

		res.Faces = append(res.Faces, Face{
			X1: f.BoundingBox.X1, Y1: f.BoundingBox.Y1, X2: f.BoundingBox.X2, Y2: f.BoundingBox.Y2,
			Score: f.Score, Embedding: emb,
		})
	}

	return res, nil
}

// Image returns the CLIP embedding and the faces of a picture (JPEG/WebP).
func (c *Client) Image(ctx context.Context, img []byte, minFaceScore float64) (*Result, error) {
	entries := map[string]any{
		"clip": map[string]any{"visual": map[string]any{"modelName": ClipModel}},
		"facial-recognition": map[string]any{
			"detection": map[string]any{
				"modelName": FaceModel,
				"options":   map[string]any{"minScore": minFaceScore},
			},
			"recognition": map[string]any{"modelName": FaceModel},
		},
	}

	res, err := c.predict(ctx, entries, "image", "picture.jpg", img)
	if err == nil && len(res.Clip) == 0 {
		err = errors.New("immich ml: no clip embedding")
	}

	return res, err
}

// Text returns the CLIP embedding of a text.
func (c *Client) Text(ctx context.Context, text string) ([]float32, error) {
	res, err := c.predict(
		ctx,
		map[string]any{"clip": map[string]any{"textual": map[string]any{"modelName": ClipModel}}},
		"text",
		"",
		[]byte(text),
	)
	if err != nil {
		return nil, err
	}

	if len(res.Clip) == 0 {
		return nil, errors.New("immich ml: no clip embedding")
	}

	return res.Clip, nil
}
