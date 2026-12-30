package api

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

func TestConversionsPage(t *testing.T) {
	admin := &Session{UserID: "chief", Role: database.RoleAdmin}
	tpl := convert.Get("flac", convert.KindAudio)

	w := callAs(admin, HandleConversionsPartial, nil)
	if body := w.Body.String(); !strings.Contains(body, "Nothing is being converted.") ||
		!strings.Contains(
			body,
			"No file is waiting.",
		) || !strings.Contains(body, "No conversion job is queued.") {
		t.Fatalf("empty page: %s", body)
	}

	_, done, err := convert.Turn(
		context.Background(),
		"/media/Music/Album/01 Running.wav",
		tpl,
		convert.SourceLibrary,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer done()

	waited := make(chan error, 1)

	go func() {
		_, d, err := convert.Turn(
			context.Background(),
			"/media/Import/02 Waiting.wav",
			tpl,
			convert.SourceImport,
		)
		if d != nil {
			d()
		}
		waited <- err
	}()

	for range 500 {
		if len(convert.Jobs()) == 2 {
			break
		}

		time.Sleep(10 * time.Millisecond)
	}

	jobs := convert.Jobs()
	if len(jobs) != 2 {
		t.Fatalf("jobs: %+v", jobs)
	}

	body := callAs(admin, HandleConversionsPartial, nil).Body.String()
	wants := []string{
		"01 Running.wav",
		"02 Waiting.wav",
		"Library",
		"Import",
		"flac",
		`&#34;conv&#34;: &#34;` + strconv.FormatUint(jobs[1].ID, 10),
	}
	for i := range wants {
		if !strings.Contains(body, wants[i]) {
			t.Errorf("page lacks %s", wants[i])
		}
	}

	body = callAs(
		admin,
		HandleConversionCancel,
		url.Values{"conv": {strconv.FormatUint(jobs[1].ID, 10)}},
	).Body.String()

	if err := <-waited; !errors.Is(err, convert.ErrCanceled) {
		t.Fatalf("waiting conversion ended with %v", err)
	}

	if strings.Contains(body, "02 Waiting.wav") || !strings.Contains(body, "01 Running.wav") {
		t.Errorf("after cancel: %s", body)
	}
}
