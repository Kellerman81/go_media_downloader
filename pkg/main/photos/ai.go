package photos

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/immichml"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// The AI tags (photo_ai_url, Immich's machine-learning container):
//   - content: CLIP compares the picture with each of ContentLabels ("a
//     photo of a beach") and the most likely ones become content tags;
//   - faces: found with their embeddings; a face joins the person whose
//     mean embedding is closest (cosine similarity at least
//     faceSimilarity), else starts a new person. Persons are named on the
//     Photos page; named persons tag their pictures.

// ContentLabel is a word CLIP tags pictures with, and the text it compares
// the picture with.
type ContentLabel struct {
	Key, Prompt string
}

// ContentLabels are the contents pictures are tagged with.
var ContentLabels = []ContentLabel{
	{"beach", "a photo of a beach"},
	{"mountains", "a photo of mountains"},
	{"lake", "a photo of a lake"},
	{"sea", "a photo of the sea"},
	{"river", "a photo of a river"},
	{"forest", "a photo of a forest"},
	{"snow", "a photo of snow"},
	{"sunset", "a photo of a sunset"},
	{"sky", "a photo of the sky and clouds"},
	{"city", "a photo of a city"},
	{"street", "a photo of a street"},
	{"building", "a photo of a building"},
	{"church", "a photo of a church"},
	{"castle", "a photo of a castle"},
	{"bridge", "a photo of a bridge"},
	{"night", "a photo taken at night"},
	{"fireworks", "a photo of fireworks"},
	{"garden", "a photo of a garden"},
	{"flowers", "a photo of flowers"},
	{"tree", "a photo of a tree"},
	{"field", "a photo of a field"},
	{"desert", "a photo of a desert"},
	{"waterfall", "a photo of a waterfall"},
	{"dog", "a photo of a dog"},
	{"cat", "a photo of a cat"},
	{"horse", "a photo of a horse"},
	{"bird", "a photo of a bird"},
	{"animals", "a photo of animals"},
	{"car", "a photo of a car"},
	{"bicycle", "a photo of a bicycle"},
	{"motorcycle", "a photo of a motorcycle"},
	{"train", "a photo of a train"},
	{"airplane", "a photo of an airplane"},
	{"boat", "a photo of a boat"},
	{"food", "a photo of food"},
	{"cake", "a photo of a cake"},
	{"drinks", "a photo of drinks"},
	{"party", "a photo of a party"},
	{"wedding", "a photo of a wedding"},
	{"birthday", "a photo of a birthday party"},
	{"christmas", "a photo of christmas"},
	{"baby", "a photo of a baby"},
	{"children", "a photo of children"},
	{"group", "a photo of a group of people"},
	{"portrait", "a portrait photo of a person"},
	{"selfie", "a selfie"},
	{"sports", "a photo of sports"},
	{"pool", "a photo of a swimming pool"},
	{"playground", "a photo of a playground"},
	{"concert", "a photo of a concert"},
	{"museum", "a photo in a museum"},
	{"kitchen", "a photo of a kitchen"},
	{"room", "a photo of a living room"},
	{"office", "a photo of an office"},
	{"document", "a photo of a document"},
	{"screenshot", "a screenshot"},
	{"map", "a map"},
	{"drawing", "a drawing"},
	{"text", "an image of text"},
}

// Zero-shot settings: CLIP's logit scale, the share of the probability a
// content needs, and how many a picture gets at most.
const (
	clipScale     = 100.0
	contentMinP   = 0.2
	contentMax    = 3
	faceMinScore  = 0.7
	faceMinPixels = 32
	// faceSimilarity is the cosine similarity a face needs to join a
	// person (Immich's default distance of 0.5).
	faceSimilarity = 0.5
	analysisSize   = 1440
)

var (
	labelMu   sync.Mutex
	labelURL  string
	labelVecs [][]float32
)

// contentVectors are the CLIP embeddings of ContentLabels (asked once per
// service address).
func contentVectors(ctx context.Context, c *immichml.Client) ([][]float32, error) {
	labelMu.Lock()
	defer labelMu.Unlock()

	if labelURL == c.BaseURL && len(labelVecs) == len(ContentLabels) {
		return labelVecs, nil
	}

	vecs := make([][]float32, len(ContentLabels))

	for contentLabelIndex := range ContentLabels {
		l := &ContentLabels[contentLabelIndex]

		v, err := c.Text(ctx, l.Prompt)
		if err != nil {
			return nil, err
		}

		vecs[contentLabelIndex] = normalize(v)
	}

	labelURL, labelVecs = c.BaseURL, vecs

	return vecs, nil
}

func normalize(v []float32) []float32 {
	var n float64

	for xIndex := range v {
		n += float64(v[xIndex]) * float64(v[xIndex])
	}

	n = math.Sqrt(n)
	if n == 0 {
		return v
	}

	out := make([]float32, len(v))
	for elementIndex := range v {
		out[elementIndex] = float32(float64(v[elementIndex]) / n)
	}

	return out
}

func dot(a, b []float32) float64 {
	var s float64

	for iteration := range min(len(a), len(b)) {
		s += float64(a[iteration]) * float64(b[iteration])
	}

	return s
}

// zeroShot are the contents a picture's embedding most likely shows.
func zeroShot(img []float32, labels [][]float32) []string {
	img = normalize(img)

	logits := make([]float64, len(labels))
	maxL := math.Inf(-1)

	for labelIndex := range labels {
		logits[labelIndex] = clipScale * dot(img, labels[labelIndex])
		maxL = math.Max(maxL, logits[labelIndex])
	}

	var sum float64

	probs := make([]float64, len(labels))
	for logitIndex := range logits {
		probs[logitIndex] = math.Exp(logits[logitIndex] - maxL)

		sum += probs[logitIndex]
	}

	idx := make([]int, len(labels))
	for elementIndex := range idx {
		idx[elementIndex] = elementIndex
	}

	slices.SortFunc(idx, func(a, b int) int { return cmp.Compare(probs[b], probs[a]) })

	var out []string

	iList := idx[:min(contentMax, len(idx))]
	for iIndex := range iList {
		if probs[iList[iIndex]]/sum >= contentMinP {
			out = append(out, ContentLabels[iList[iIndex]].Key)
		}
	}

	return out
}

func vecBytes(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for elementIndex := range v {
		binary.LittleEndian.PutUint32(b[4*elementIndex:], math.Float32bits(v[elementIndex]))
	}

	return b
}

func bytesVec(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for elementIndex := range v {
		v[elementIndex] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*elementIndex:]))
	}

	return v
}

// person is a face group while analysing.
type person struct {
	id      uint
	name    string
	mean    []float32 // normalized mean of its faces
	faces   int
	changed bool
}

// assign returns the person a face (normalized embedding) belongs to,
// starting a new one when none is close enough.
func assign(persons *[]*person, emb []float32) *person {
	var best *person

	bestSim := faceSimilarity

	items := *persons
	for itemIndex := range items {
		p := items[itemIndex]
		if s := dot(p.mean, emb); s >= bestSim {
			best, bestSim = p, s
		}
	}

	if best == nil {
		best = &person{id: database.AddPicturePerson(vecBytes(emb)), mean: emb, faces: 1}
		*persons = append(*persons, best)

		return best
	}

	n := float32(best.faces)
	mean := make([]float32, len(emb))

	for meanIndex := range mean {
		mean[meanIndex] = (best.mean[meanIndex]*n + emb[meanIndex]) / (n + 1)
	}

	best.mean, best.faces, best.changed = normalize(mean), best.faces+1, true

	return best
}

// analysisImage is the picture upright as JPEG, at most analysisSize
// pixels on its longest side (faces need some resolution, CLIP takes 224).
func analysisImage(ctx context.Context, p *database.Picture) ([]byte, error) {
	return renderImage(
		ctx,
		p,
		fmt.Sprintf(
			"scale=%d:%d:force_original_aspect_ratio=decrease:flags=lanczos,format=yuvj420p",
			analysisSize,
			analysisSize,
		),
		[]string{"-c:v", "mjpeg", "-q:v", "3", "-f", "image2pipe", "pipe:1"},
	)
}

var (
	analyzeMu      sync.Mutex
	analyzing      atomic.Bool
	analyzedRun    atomic.Int64 // pictures done in the running analysis
	analyzeLastErr atomic.Pointer[string]
)

// AIStatus reports whether an analysis runs, how many pictures it has done
// and why the last one stopped early ("" when it didn't).
func AIStatus() (running bool, done int, lastErr string) {
	if p := analyzeLastErr.Load(); p != nil {
		lastErr = *p
	}

	return analyzing.Load(), int(analyzedRun.Load()), lastErr
}

func setAnalyzeErr(msg string) { analyzeLastErr.Store(new(msg)) }

// pictureError is a picture the analysis couldn't prepare (unreadable,
// undecodable), not a failure of the service.
type pictureError struct{ err error }

func (e *pictureError) Error() string { return e.err.Error() }
func (e *pictureError) Unwrap() error { return e.err }

// AnalyzeAll has the AI service look at the pictures it hasn't seen (the
// newest first); it stops when the service fails three times in a row.
func AnalyzeAll(ctx context.Context) {
	g := config.GetSettingsGeneral()
	if g == nil || g.PhotoAIURL == "" {
		return
	}

	analyzeWith(ctx, g.PhotoAIURL)
}

// analyzeWith is AnalyzeAll with the service at url.
func analyzeWith(ctx context.Context, url string) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()

	analyzing.Store(true)
	analyzedRun.Store(0)
	setAnalyzeErr("")

	defer analyzing.Store(false)

	client := immichml.New(url)

	labels, err := contentVectors(ctx, client)
	if err != nil {
		setAnalyzeErr(logger.JoinStrings("AI service not reachable: ", err.Error()))
		logger.Logtype("warn", 0).
			Err(err).
			Str("url", url).
			Msg("Photos: AI service not reachable")

		return
	}

	var persons []*person

	items := database.PicturePersons()
	for itemIndex := range items {
		p := items[itemIndex]

		persons = append(
			persons,
			&person{id: p.ID, name: p.Name, mean: normalize(bytesVec(p.Embedding)), faces: p.Faces},
		)
	}

	defer func() {
		items := persons
		for itemIndex2 := range items {
			p := items[itemIndex2]
			if p.changed {
				database.UpdatePicturePerson(&p.id, vecBytes(p.mean), &p.faces)
			}
		}
	}()

	done, fails, retried := 0, 0, false

	for ctx.Err() == nil {
		batch := database.PicturesToAnalyze(new(50))
		if len(batch) == 0 {
			if retried {
				break
			}

			// The ones that failed before come last: tried first, a few
			// that always fail stopped every run before the new ones.
			retried = true

			database.RetryFailedAnalysis()

			continue
		}

		for batchIndex := range batch {
			if ctx.Err() != nil {
				return
			}

			if err := analyzePicture(
				ctx,
				client,
				&batch[batchIndex],
				labels,
				&persons,
			); err != nil {
				database.SetPictureAIState(&batch[batchIndex].ID, new(2))

				// A picture that can't be read or decoded says nothing
				// about the service: counting it, the same few broken
				// newest pictures stopped every run before the rest.
				var pe *pictureError
				if !errors.As(err, &pe) {
					fails++
				}

				logger.Logtype("warn", 0).
					Err(err).
					Str("file", batch[batchIndex].Location).
					Msg("Photos: AI analysis failed")

				if fails >= 3 {
					setAnalyzeErr(
						logger.JoinStrings("stopped after 3 failures in a row: ", err.Error()),
					)

					return
				}

				continue
			}

			fails = 0
			done++

			analyzedRun.Add(1)

			if done%200 == 0 {
				logger.Logtype("info", 0).Int("done", done).Msg("Photos: AI analysis")
			}
		}
	}

	if done > 0 {
		logger.Logtype("info", 0).
			Int("done", done).
			Int("persons", len(persons)).
			Msg("Photos: AI analysis finished")
	}
}

func analyzePicture(
	ctx context.Context,
	client *immichml.Client,
	p *database.Picture,
	labels [][]float32,
	persons *[]*person,
) error {
	img, err := analysisImage(ctx, p)
	if err != nil {
		return &pictureError{err: err}
	}

	res, err := client.Image(ctx, img, faceMinScore)
	if err != nil {
		return err
	}

	database.SetPictureTags(&p.ID, new("ai"), new("content"), zeroShot(res.Clip, labels))

	var (
		faces []database.PictureFace
		names []string
	)

	items := res.Faces
	for itemIndex := range items {
		f := items[itemIndex]
		if res.Width == 0 || res.Height == 0 || f.X2-f.X1 < faceMinPixels ||
			f.Y2-f.Y1 < faceMinPixels ||
			len(f.Embedding) == 0 {
			continue
		}

		emb := normalize(f.Embedding)
		who := assign(persons, emb)

		if who.name != "" {
			names = append(names, who.name)
		}

		w, h := float64(res.Width), float64(res.Height)
		box := logger.JoinStrings(strconv.FormatFloat(
			f.X1/w,
			'f',
			4,
			64,
		), ",", strconv.FormatFloat(
			f.Y1/h,
			'f',
			4,
			64,
		), ",", strconv.FormatFloat(
			f.X2/w,
			'f',
			4,
			64,
		), ",", strconv.FormatFloat(
			f.Y2/h,
			'f',
			4,
			64,
		))

		faces = append(
			faces,
			database.PictureFace{
				PersonID:  who.id,
				Box:       box,
				Score:     f.Score,
				Embedding: vecBytes(emb),
			},
		)
	}

	database.ReplacePictureFaces(&p.ID, faces)
	database.SetPictureTags(&p.ID, new("ai"), new("person"), names)
	database.SetPictureAIState(&p.ID, new(1))

	return nil
}

// FaceImage is a square picture of a face (made once, kept in the cache).
func FaceImage(ctx context.Context, f *database.PictureFace) (string, error) {
	out := filepath.Join(
		CacheDir(),
		"faces",
		logger.JoinStrings(strconv.FormatUint(uint64(f.ID), 10), ".webp"),
	)
	if Made(out) {
		return out, nil
	}

	p, err := database.GetPicture(&f.PictureID)
	if err != nil || p == nil {
		return "", fmt.Errorf("picture of face %d: %w", f.ID, err)
	}

	var x1, y1, x2, y2 float64

	if _, err := fmt.Sscanf(f.Box, "%g,%g,%g,%g", &x1, &y1, &x2, &y2); err != nil {
		return "", err
	}

	// The face with a margin around it.
	mx, my := (x2-x1)*0.35, (y2-y1)*0.35

	x1, y1, x2, y2 = math.Max(0, x1-mx), math.Max(0, y1-my), math.Min(1, x2+mx), math.Min(1, y2+my)

	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}

	dir, err := os.MkdirTemp(filepath.Dir(out), ".face-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	tmp := filepath.Join(dir, "preview.webp")
	chain := fmt.Sprintf(
		"crop=iw*%.4f:ih*%.4f:iw*%.4f:ih*%.4f,scale=160:160:force_original_aspect_ratio=increase,crop=160:160",
		x2-x1,
		y2-y1,
		x1,
		y1,
	)

	if _, err := renderImage(
		ctx,
		p,
		chain,
		[]string{"-c:v", "libwebp", "-quality", "80", tmp},
	); err != nil {
		return "", err
	}

	return out, os.Rename(tmp, out)
}

// ErrAnalyzing: the analysis is running, which keeps the persons in memory.
var ErrAnalyzing = errors.New("the picture analysis is running")

// MoveFace gives one face another person: the person with the name (a new
// one when nobody has it), or a new unknown person for "". The means of
// both persons follow, so later scans match their faces correctly.
func MoveFace(faceID *uint, name *string) error {
	if !analyzeMu.TryLock() {
		return ErrAnalyzing
	}

	defer analyzeMu.Unlock()

	f, err := database.GetPictureFace(faceID)
	if err != nil || f == nil || f.ID == 0 {
		return fmt.Errorf("face %d: %w", *faceID, logger.ErrNotFound)
	}

	target := uint(0)
	if *name != "" {
		target = database.PicturePersonByName(name)
	}

	if target == f.PersonID && target != 0 {
		return nil
	}

	if target == 0 {
		target = database.AddPicturePerson(f.Embedding)
		if target == 0 {
			return fmt.Errorf("new person for face %d: %w", *faceID, logger.ErrNotFound)
		}

		if *name != "" {
			database.NamePicturePerson(&target, name)
		}
	}

	old := f.PersonID
	database.SetPictureFacePerson(&f.ID, &target)

	for _, id := range []uint{old, target} {
		embs := database.PicturePersonEmbeddings(&id)
		if len(embs) == 0 {
			continue
		}

		var mean []float32

		for bIndex := range embs {
			v := normalize(bytesVec(embs[bIndex]))
			if mean == nil {
				mean = make([]float32, len(v))
			}

			for iteration := range min(len(v), len(mean)) {
				mean[iteration] += v[iteration]
			}
		}

		database.UpdatePicturePerson(&id, vecBytes(normalize(mean)), new(len(embs)))
	}

	return nil
}
