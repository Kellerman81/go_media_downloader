package openaiimage

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEdit(t *testing.T) {
	var got struct{ auth, prompt, model, format, mime string }

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/images/edits":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
			}

			f, h, err := r.FormFile("image")
			if err != nil {
				t.Fatal(err)
			}

			body, _ := io.ReadAll(f)
			got.auth, got.prompt, got.model, got.format = r.Header.Get(
				"Authorization",
			), r.FormValue(
				"prompt",
			), r.FormValue(
				"model",
			), r.FormValue(
				"response_format",
			)
			got.mime = h.Header.Get("Content-Type")

			if string(body) != "jpegdata" {
				t.Errorf("image = %q", body)
			}

			if r.FormValue("model") == "url-model" {
				_ = json.NewEncoder(w).
					Encode(map[string]any{"data": []map[string]string{{"url": "http://" + r.Host + "/result.png"}}})

				return
			}

			_ = json.NewEncoder(w).
				Encode(map[string]any{"data": []map[string]string{{"b64_json": base64.StdEncoding.EncodeToString([]byte("pngdata"))}}})
		case "/result.png":
			_, _ = w.Write([]byte("fetched"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := NewProvider(srv.URL+"/v1", "sk-test", "test")

	out, err := p.Edit(
		context.Background(),
		[]byte("jpegdata"),
		"image/jpeg",
		"make it sunset",
		"gpt-image-1",
	)
	if err != nil {
		t.Fatal(err)
	}

	if string(out) != "pngdata" || got.auth != "Bearer sk-test" || got.prompt != "make it sunset" ||
		got.model != "gpt-image-1" || got.format != "" || got.mime != "image/jpeg" {
		t.Errorf("out %q, request %+v", out, got)
	}

	out, err = p.Edit(context.Background(), []byte("jpegdata"), "image/jpeg", "x", "url-model")
	if err != nil || string(out) != "fetched" || got.format != "b64_json" {
		t.Errorf("url result %q %v, format %q", out, err, got.format)
	}
}
