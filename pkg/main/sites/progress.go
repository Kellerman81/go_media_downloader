package sites

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Progress is how far a download is, from yt-dlp's progress lines.
type Progress struct {
	Speed, ETA  string
	Phase       string // PhaseDownload, PhaseProcessing or PhaseImport
	Done, Total int64  // bytes of the current file (Total 0: not known)
	Percent     float64
}

// Phases of a download.
const (
	PhaseWaiting    = ""
	PhaseDownload   = "download"
	PhaseProcessing = "processing" // merging, extracting the audio, tagging
	PhaseImport     = "import"
)

// progressMark starts the lines of the progress template, which yt-dlp
// writes to stdout between the file paths of --print.
const progressMark = "GMDPROG "

var progressArgs = []string{
	"--progress",
	"--newline",
	"--progress-template",
	"download:" + progressMark + "%(progress._percent_str)s|%(progress._speed_str)s|%(progress._eta_str)s|%(progress.downloaded_bytes)s|%(progress.total_bytes,total_bytes_estimate)s",
}

type progressKey struct{}

// WithProgress makes Download report its progress to fn.
func WithProgress(ctx context.Context, fn func(Progress)) context.Context {
	return context.WithValue(ctx, progressKey{}, fn)
}

func progressFunc(ctx context.Context) func(Progress) {
	fn, _ := ctx.Value(progressKey{}).(func(Progress))
	return fn
}

// parseProgress reads a line of the progress template.
func parseProgress(line string) (Progress, bool) {
	rest, ok := strings.CutPrefix(line, progressMark)
	if !ok {
		return Progress{}, false
	}

	f := strings.Split(rest, "|")
	if len(f) < 5 {
		return Progress{}, false
	}

	p := Progress{Phase: PhaseDownload}

	p.Percent, _ = strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(f[0]), "%"), 64)

	if s := strings.TrimSpace(f[1]); s != "" && !strings.HasPrefix(s, "Unknown") && s != "NA" {
		p.Speed = s
	}

	if s := strings.TrimSpace(f[2]); s != "" && s != "Unknown" && s != "NA" {
		p.ETA = s
	}

	p.Done, _ = strconv.ParseInt(strings.TrimSpace(f[3]), 10, 64)

	total, _ := strconv.ParseFloat(strings.TrimSpace(f[4]), 64)

	p.Total = int64(total)

	if p.Percent >= 100 {
		p.Phase = PhaseProcessing
	}

	return p, true
}

// progressWriter hands yt-dlp's progress lines to fn and keeps every other
// line of stdout.
type progressWriter struct {
	fn   func(Progress)
	out  bytes.Buffer
	line []byte
}

func (w *progressWriter) Write(b []byte) (int, error) {
	n := len(b)

	for len(b) > 0 {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			w.line = append(w.line, b...)
			break
		}

		w.line = append(w.line, b[:i]...)
		w.flush()

		b = b[i+1:]
	}

	return n, nil
}

func (w *progressWriter) flush() {
	if len(w.line) == 0 {
		return
	}

	if p, ok := parseProgress(string(w.line)); ok {
		w.fn(p)
	} else {
		w.out.Write(w.line)
		w.out.WriteByte('\n')
	}

	w.line = w.line[:0]
}

// Active is a download of the External Sites page that waits for its turn
// or runs, with the worker job it runs in.
type Active struct {
	Started time.Time // zero while waiting
	Job     string
	Progress
	ID int64
}

// active are the downloads waiting and running. A mutex: the page needs
// them as they are now, and they are a handful.
var active struct {
	mu   sync.Mutex
	list map[int64]*Active
}

// Track lists the download id (a site_downloads row) running in the
// worker job as waiting.
func Track(id int64, job string) {
	active.mu.Lock()
	defer active.mu.Unlock()

	if active.list == nil {
		active.list = make(map[int64]*Active)
	}

	active.list[id] = &Active{ID: id, Job: job}
}

// Update changes the download's state; a zero Started is set to now.
func Update(id int64, p Progress) {
	active.mu.Lock()
	defer active.mu.Unlock()

	a := active.list[id]
	if a == nil {
		return
	}

	if a.Started.IsZero() {
		a.Started = time.Now()
	}

	a.Progress = p
}

// Untrack removes the download once it has ended.
func Untrack(id int64) {
	active.mu.Lock()
	delete(active.list, id)
	active.mu.Unlock()
}

// Downloads are the downloads waiting and running.
func Downloads() map[int64]Active {
	active.mu.Lock()
	defer active.mu.Unlock()

	out := make(map[int64]Active, len(active.list))
	for id, a := range active.list {
		out[id] = *a
	}

	return out
}
