package photos

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/immichml"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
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

	pics := database.PicturesToAnalyze(new(10))
	if len(pics) != 2 {
		t.Fatalf("to analyse: %d", len(pics))
	}

	for picIndex := range pics {
		if err := analyzePicture(
			context.Background(),
			immichml.New(srv.URL),
			&pics[picIndex],
			labels,
			&persons,
		); err != nil {
			t.Fatal(err)
		}
	}

	if len(persons) != 2 || persons[0].faces != 2 || persons[1].faces != 1 {
		t.Fatalf("persons: %d %+v", len(persons), persons)
	}

	if len(database.PicturesToAnalyze(new(10))) != 0 {
		t.Error("pictures still to analyse")
	}

	tagsOf := func(id uint, kind string) []string {
		var out []string

		tgs := database.PictureTags(&id)
		for tgIndex := range tgs {
			tg := tgs[tgIndex]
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

	database.NamePicturePerson(&persons[0].id, new("Anna"))

	for picIndex2 := range pics {
		if !slices.Contains(tagsOf(pics[picIndex2].ID, "person"), "Anna") {
			t.Errorf(
				"picture %d not tagged Anna: %v",
				picIndex2,
				tagsOf(pics[picIndex2].ID, "person"),
			)
		}
	}

	// Naming Ben "anna" too joins his group into Anna's.
	if kept := database.NamePicturePerson(&persons[1].id, new("anna")); kept != persons[0].id {
		t.Errorf("merged into %d, want %d", kept, persons[0].id)
	}

	if n := len(database.PicturePersons()); n != 1 {
		t.Errorf("persons after merging: %d", n)
	}
}

func TestZeroShotNothingSure(t *testing.T) {
	// A picture equally like everything gets no content.
	labels := make([][]float32, len(ContentLabels))
	for labelIndex := range labels {
		labels[labelIndex] = make([]float32, len(ContentLabels))
		labels[labelIndex][labelIndex] = 1
	}

	flat := make([]float32, len(ContentLabels))
	for flatIndex := range flat {
		flat[flatIndex] = 1
	}

	if got := zeroShot(flat, labels); len(got) != 0 {
		t.Errorf("got %v", got)
	}

	if !strings.Contains(
		logger.JoinStringsSep(zeroShot(labels[3], labels), ","),
		ContentLabels[3].Key,
	) {
		t.Error("clear match missing")
	}
}

// TestMoveFace: a face changes its person alone; the pictures' person
// tags, the persons' means and an emptied person follow.
func TestMoveFace(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	if err := database.ExecNErr(
		"insert into pictures (id, media_group, location, folder, file_size, file_mtime) values " +
			"(1, 'family', '/p/a.jpg', '', 1, 1), (2, 'family', '/p/b.jpg', '', 1, 1)",
	); err != nil {
		t.Fatal(err)
	}

	x, y := vecBytes([]float32{1, 0}), vecBytes([]float32{0, 1})
	anna := database.AddPicturePerson(x)
	database.ReplacePictureFaces(new(uint(1)), []database.PictureFace{
		{PersonID: anna, Box: "0.1,0,0.2,0.1", Embedding: x},
		{PersonID: anna, Box: "0.5,0,0.6,0.1", Embedding: x},
	})
	database.ReplacePictureFaces(
		new(uint(2)),
		[]database.PictureFace{{PersonID: anna, Box: "0.1,0,0.2,0.1", Embedding: y}},
	)
	database.NamePicturePerson(&anna, new("Anna"))

	faces := database.PictureFacesOf(new(uint(1)))
	if len(faces) != 2 || faces[0].Name != "Anna" || faces[0].Group != 3 {
		t.Fatalf("faces %+v", faces)
	}

	persons := func(id uint) string {
		var out []string
		tgs := database.PictureTags(&id)
		for tgIndex := range tgs {
			tg := tgs[tgIndex]
			if tg.Kind == "person" {
				out = append(out, tg.Value)
			}
		}

		return logger.JoinStringsSep(out, ",")
	}

	if err := MoveFace(&faces[0].ID, new("Ben")); err != nil {
		t.Fatal(err)
	}

	if got := persons(1); got != "Anna,Ben" {
		t.Errorf("picture 1 after Ben: %q", got)
	}

	if err := MoveFace(&faces[1].ID, new("")); err != nil {
		t.Fatal(err)
	}

	if got := persons(1); got != "Ben" {
		t.Errorf("picture 1 without Anna: %q", got)
	}

	other := database.PictureFacesOf(new(uint(2)))[0]
	if err := MoveFace(&other.ID, new("ben")); err != nil {
		t.Fatal(err)
	}

	if got := persons(2); got != "Ben" {
		t.Errorf("picture 2: %q", got)
	}

	if database.PicturePersonByName(new("Anna")) != 0 {
		t.Error("Anna has no faces any more but is still there")
	}

	ben := database.PicturePersonByName(new("Ben"))
	items := database.PicturePersons()
	for itemIndex := range items {
		p := items[itemIndex]
		if p.ID != ben {
			continue
		}

		// The mean of x and y, normalized.
		if m := bytesVec(
			p.Embedding,
		); p.Faces != 2 || math.Abs(float64(m[0]-m[1])) > 1e-6 ||
			m[0] < 0.7 {
			t.Errorf("Ben: %d faces, mean %v", p.Faces, m)
		}
	}
}

// TestAnalyzePictureBrokenFile: a picture that can't be decoded is a
// picture error, which doesn't count toward stopping the run.
func TestAnalyzePictureBrokenFile(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.jpg")
	if err := os.WriteFile(bad, []byte("not a picture"), 0o644); err != nil {
		t.Fatal(err)
	}

	var persons []*person

	err := analyzePicture(
		context.Background(),
		immichml.New("http://127.0.0.1:1"),
		&database.Picture{Location: bad},
		nil,
		&persons,
	)

	var pe *pictureError
	if !errors.As(err, &pe) {
		t.Errorf("error %v is no picture error", err)
	}
}

// TestAnalyzeAllFailedLast: pictures the service failed on before don't stop
// the run before the new ones.
func TestAnalyzeAllFailedLast(t *testing.T) {
	needFFmpeg(t)

	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	// The first picture is answered, every later one is an error.
	fake := fakeImmich(t, nil)
	defer fake.Close()

	images := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("text") == "" {
			if images++; images > 1 {
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
		}

		fake.Config.Handler.ServeHTTP(w, r)
	}))
	defer srv.Close()

	root := t.TempDir()
	names := []string{"a.jpg", "b.jpg", "c.jpg", "d.jpg"}
	for i := range names {
		copyFile(t, "testdata/sample.jpg", filepath.Join(root, names[i]))
	}

	ScanGroup(context.Background(), &config.MediaTypeConfig{
		Name: "family",
		Data: []config.MediaDataConfig{{CfgPath: &config.PathsConfig{Path: root}}},
	})

	pics := database.PicturesToAnalyze(new(10))
	if len(pics) != 4 {
		t.Fatalf("to analyse: %d", len(pics))
	}

	// All but the last in line failed before.
	for i := range pics[:3] {
		database.SetPictureAIState(&pics[i].ID, new(2))
	}

	analyzeWith(context.Background(), srv.URL)

	if state := database.Getdatarow[int](false,
		"select ai_state from pictures where id = ?", &pics[3].ID); state != 1 {
		t.Errorf("the new picture wasn't analysed: state %d", state)
	}

	if images != 4 {
		t.Errorf("%d pictures sent, want 4", images)
	}
}
