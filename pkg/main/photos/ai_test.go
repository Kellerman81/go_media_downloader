package photos

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/immichml"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// fakeImmich answers like Immich's /predict: a text gets a one-hot vector
// at its label's index; every picture shows a "dog" and the faces given
// by faces (in call order).
func fakeImmich(t *testing.T, faces [][]map[string]any) *httptest.Server {
	t.Helper()

	dim := len(ContentLabels)
	dog := slices.IndexFunc(ContentLabels, func(l ContentLabel) bool { return l.Key == "dog" })
	call := 0

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/predict" {
			http.NotFound(w, r)
			return
		}

		vec := make([]float32, dim)

		if text := r.FormValue("text"); text != "" {
			vec[slices.IndexFunc(ContentLabels, func(l ContentLabel) bool { return l.Prompt == text })] = 1
			b, _ := json.Marshal(vec)
			_ = json.NewEncoder(w).Encode(map[string]any{"clip": string(b)})

			return
		}

		if _, _, err := r.FormFile("image"); err != nil {
			http.Error(w, "no image", http.StatusBadRequest)
			return
		}

		vec[dog] = 1
		b, _ := json.Marshal(vec)

		var fs []map[string]any
		if call < len(faces) {
			fs = faces[call]
		}

		call++

		_ = json.NewEncoder(w).
			Encode(map[string]any{"clip": string(b), "facial-recognition": fs, "imageWidth": 1000, "imageHeight": 500})
	}))
}

func face(x1 float64, emb []float32) map[string]any {
	b, _ := json.Marshal(emb)
	return map[string]any{
		"boundingBox": map[string]float64{"x1": x1, "y1": 100, "x2": x1 + 100, "y2": 200},
		"embedding":   string(b),
		"score":       0.9,
	}
}

// TestAnalyzeAll: content tags from CLIP, faces that look alike grouped
// into one person, a name tags the person's pictures; two groups named the
// same become one.
func TestAnalyzeAll(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	anna, anna2, ben := []float32{1, 0.1, 0}, []float32{0.95, 0.15, 0.05}, []float32{0, 0.1, 1}
	srv := fakeImmich(t, [][]map[string]any{
		{face(100, anna), face(600, ben)},
		{
			face(300, anna2),
			{
				"boundingBox": map[string]float64{"x1": 1, "y1": 1, "x2": 10, "y2": 10},
				"embedding":   "[1,0,0]",
				"score":       0.8,
			},
		},
	})
	defer srv.Close()

	root := t.TempDir()
	copyFile(t, "testdata/sample.jpg", filepath.Join(root, "a.jpg"))
	copyFile(t, "testdata/sample.png", filepath.Join(root, "b.png"))
	ScanGroup(
		context.Background(),
		&config.MediaTypeConfig{
			Name: "family",
			Data: []config.MediaDataConfig{{CfgPath: &config.PathsConfig{Path: root}}},
		},
	)

	labels, err := contentVectors(context.Background(), immichml.New(srv.URL))
	if err != nil {
		t.Fatal(err)
	}

	var persons []*person

	pics := database.PicturesToAnalyze(10)
	if len(pics) != 2 {
		t.Fatalf("to analyse: %d", len(pics))
	}

	for i := range pics {
		if err := analyzePicture(
			context.Background(),
			immichml.New(srv.URL),
			&pics[i],
			labels,
			&persons,
		); err != nil {
			t.Fatal(err)
		}
	}

	if len(persons) != 2 || persons[0].faces != 2 || persons[1].faces != 1 {
		t.Fatalf("persons: %d %+v", len(persons), persons)
	}

	if len(database.PicturesToAnalyze(10)) != 0 {
		t.Error("pictures still to analyse")
	}

	tagsOf := func(id uint, kind string) []string {
		var out []string

		for _, tg := range database.PictureTags(id) {
			if tg.Kind == kind {
				out = append(out, tg.Value)
			}
		}

		return out
	}

	if got := tagsOf(pics[0].ID, "content"); !slices.Equal(got, []string{"dog"}) {
		t.Errorf("content tags: %v", got)
	}

	// The tiny face (9 px) was left out.
	if n := database.Getdatarow[int](
		false,
		"select count() from picture_faces where picture_id = ?",
		&pics[1].ID,
	); n != 1 {
		t.Errorf("faces of the second picture: %d", n)
	}

	database.NamePicturePerson(persons[0].id, "Anna")

	for i := range pics {
		if !slices.Contains(tagsOf(pics[i].ID, "person"), "Anna") {
			t.Errorf("picture %d not tagged Anna: %v", i, tagsOf(pics[i].ID, "person"))
		}
	}

	// Naming Ben "anna" too joins his group into Anna's.
	if kept := database.NamePicturePerson(persons[1].id, "anna"); kept != persons[0].id {
		t.Errorf("merged into %d, want %d", kept, persons[0].id)
	}

	if n := len(database.PicturePersons()); n != 1 {
		t.Errorf("persons after merging: %d", n)
	}
}

func TestZeroShotNothingSure(t *testing.T) {
	// A picture equally like everything gets no content.
	labels := make([][]float32, len(ContentLabels))
	for i := range labels {
		labels[i] = make([]float32, len(ContentLabels))
		labels[i][i] = 1
	}

	flat := make([]float32, len(ContentLabels))
	for i := range flat {
		flat[i] = 1
	}

	if got := zeroShot(flat, labels); len(got) != 0 {
		t.Errorf("got %v", got)
	}

	if !strings.Contains(strings.Join(zeroShot(labels[3], labels), ","), ContentLabels[3].Key) {
		t.Error("clear match missing")
	}
}
