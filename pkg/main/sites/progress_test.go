package sites

import (
	"fmt"
	"testing"
)

func TestParseProgress(t *testing.T) {
	cases := []struct {
		line string
		want Progress
		ok   bool
	}{
		{
			"GMDPROG  36.2%|   2.00MiB/s|00:01|1047552|2891435",
			Progress{
				Phase:   PhaseDownload,
				Percent: 36.2,
				Speed:   "2.00MiB/s",
				ETA:     "00:01",
				Done:    1047552,
				Total:   2891435,
			},
			true,
		},
		{
			"GMDPROG   0.0%| Unknown B/s|Unknown|1024|NA",
			Progress{Phase: PhaseDownload, Done: 1024},
			true,
		},
		{
			"GMDPROG 100.0%|1.99MiB/s|NA|2891435|2891435.0",
			Progress{
				Phase:   PhaseProcessing,
				Percent: 100,
				Speed:   "1.99MiB/s",
				Done:    2891435,
				Total:   2891435,
			},
			true,
		},
		{"/data/import/Clip/Clip.mkv", Progress{}, false},
		{"GMDPROG broken", Progress{}, false},
	}

	for i := range cases {
		got, ok := parseProgress(cases[i].line)
		if ok != cases[i].ok || got != cases[i].want {
			t.Errorf(
				"%q: got %+v %v, want %+v %v",
				cases[i].line,
				got,
				ok,
				cases[i].want,
				cases[i].ok,
			)
		}
	}
}

func TestProgressWriter(t *testing.T) {
	var got []Progress

	w := &progressWriter{fn: func(p Progress) { got = append(got, p) }}

	// Lines split across writes, as a pipe delivers them.
	for _, part := range []string{"GMDPROG  50.0%|1MiB/s|00:0", "1|5|10\n/import/a", ".mkv\nGMDPROG 100.0%|1MiB/s|NA|10|10\n/import/b.mkv"} {
		fmt.Fprint(w, part)
	}

	w.flush()

	if len(got) != 2 || got[0].Percent != 50 || got[1].Phase != PhaseProcessing {
		t.Fatalf("progress: %+v", got)
	}

	if s := w.out.String(); s != "/import/a.mkv\n/import/b.mkv\n" {
		t.Fatalf("stdout: %q", s)
	}
}

func TestDownloads(t *testing.T) {
	Track(7, "Download x: y")

	a, ok := Downloads()[7]
	if !ok || !a.Started.IsZero() || a.Phase != PhaseWaiting {
		t.Fatalf("waiting: %+v %v", a, ok)
	}

	Update(7, Progress{Phase: PhaseDownload, Percent: 10})

	if a = Downloads()[7]; a.Started.IsZero() || a.Percent != 10 {
		t.Fatalf("running: %+v", a)
	}

	Untrack(7)

	if _, ok := Downloads()[7]; ok {
		t.Fatal("still listed")
	}
}
