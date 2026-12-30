// Package openaiimage edits pictures by a text prompt through an
// OpenAI-compatible images API (POST /images/edits): OpenAI itself
// (gpt-image-1) or a compatible self-hosted server such as stable-diffusion.cpp's sd-server.
package openaiimage

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// maxResult caps a picture fetched from a result URL.
const maxResult = 64 << 20

// Provider is a client for one images API.
type Provider struct {
	*base.BaseClient
	key string
}

// NewProvider creates a client for the API at baseURL, e.g.
// "https://api.openai.com/v1".
func NewProvider(baseURL, apiKey, userAgent string) *Provider {
	return &Provider{
		BaseClient: base.NewBaseClient(base.ClientConfig{
			Name:    "openaiimage",
			BaseURL: baseURL,
			// An edit takes from seconds to a few minutes.
			Timeout:          5 * time.Minute,
			RateLimitCalls:   5,
			RateLimitSeconds: 60,
			UserAgent:        userAgent,
		}),
		key: apiKey,
	}
}

type editResponse struct {
	Data  []editResponseData `json:"data"`
	Error *editResponseError `json:"error"`
}

type editResponseError struct {
	Message string `json:"message"`
}

type editResponseData struct {
	B64  string `json:"b64_json"`
	URL  string `json:"url"`
	Text string `json:"revised_prompt"`
}

// Edit sends a picture (PNG, JPEG or WebP; mime is its type) with the
// prompt and returns the edited picture as the API sends it (PNG for
// OpenAI).
func (p *Provider) Edit(
	ctx context.Context,
	img []byte,
	mime, prompt, model string,
) ([]byte, error) {
	var buf bytes.Buffer

	mw := multipart.NewWriter(&buf)

	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="image"; filename="image`+extOf(mime)+`"`)
	h.Set("Content-Type", mime)

	fw, err := mw.CreatePart(h)
	if err != nil {
		return nil, fmt.Errorf("building the edit request: %w", err)
	}

	if _, err := fw.Write(img); err != nil {
		return nil, fmt.Errorf("building the edit request: %w", err)
	}

	fields := [][2]string{{"prompt", prompt}, {"n", "1"}}
	if model != "" {
		fields = append(fields, [2]string{"model", model})
	}

	// dall-e-2 and most compatible servers send a URL unless asked;
	// gpt-image-1 always answers with base64 and refuses the field.
	if model != "gpt-image-1" && model != "gpt-image-1-mini" {
		fields = append(fields, [2]string{"response_format", "b64_json"})
	}

	for i := range fields {
		if err := mw.WriteField(fields[i][0], fields[i][1]); err != nil {
			return nil, fmt.Errorf("building the edit request: %w", err)
		}
	}

	if err := mw.Close(); err != nil {
		return nil, fmt.Errorf("building the edit request: %w", err)
	}

	headers := map[string]string{"Content-Type": mw.FormDataContentType()}
	if p.key != "" {
		headers["Authorization"] = logger.JoinStrings("Bearer ", p.key)
	}

	var res editResponse

	if err := p.MakeRequestWithHeaders(
		ctx,
		http.MethodPost,
		"/images/edits",
		&buf,
		&res,
		nil,
		headers,
	); err != nil {
		return nil, err
	}

	if res.Error != nil && res.Error.Message != "" {
		return nil, errors.New(res.Error.Message)
	}

	if len(res.Data) == 0 {
		return nil, errors.New("the images API returned no picture")
	}

	if res.Data[0].B64 != "" {
		return base64.StdEncoding.DecodeString(res.Data[0].B64)
	}

	if res.Data[0].URL == "" {
		return nil, errors.New("the images API returned no picture")
	}

	return p.fetch(ctx, res.Data[0].URL)
}

// fetch downloads a result picture.
func (p *Provider) fetch(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := p.GetHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching the edited picture: HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResult+1))
	if err != nil {
		return nil, err
	}

	if len(data) > maxResult {
		return nil, errors.New("the edited picture is too big")
	}

	return data, nil
}

func extOf(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	default:
		return ".jpg"
	}
}
