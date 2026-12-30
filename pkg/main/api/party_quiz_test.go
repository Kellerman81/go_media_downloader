package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

func TestMakeQuiz(t *testing.T) {
	songs := make([]partySong, 0, 12)
	for i := range 12 {
		songs = append(songs, partySong{
			ID: uint(i + 1), Title: "Song " + string(rune('A'+i)), Artist: "Band " + string(rune('A'+i/2)), year: 1980 + i, run: 200,
		})
	}

	songs[0].run = 20
	songs[1].Artist = ""

	list := makeQuiz(songs, 8, 1990)
	if len(list) != 8 {
		t.Fatalf("%d questions", len(list))
	}

	for _, q := range list {
		want := map[string]string{"title": q.song.Title, "artist": q.song.Artist, "year": strconv.Itoa(q.song.year)}[q.kind]
		if len(q.choices) != 4 || q.choices[q.right] != want {
			t.Errorf("%s of %v: %v, right %d", q.kind, q.song, q.choices, q.right)
		}

		if sorted := slices.Compact(slices.Sorted(slices.Values(q.choices))); len(sorted) != 4 {
			t.Errorf("an answer twice: %v", q.choices)
		}

		if q.song.ID == 1 || slices.Contains(q.choices, "") {
			t.Errorf("a jingle or no artist: %+v", q)
		}

		if q.kind == "year" && q.choices[3] > "1990" {
			t.Errorf("a year to come: %v", q.choices)
		}
	}

	if list := makeQuiz(songs[:3], 5, 0); len(list) != 0 {
		t.Errorf("a quiz of three songs: %+v", list)
	}

	// Both would be right.
	both := []partySong{{Title: "a", Artist: "Band"}, {Title: "b", Artist: "Band feat. X"}, {Title: "c", Artist: "Trio"}, {Title: "d", Artist: "Duo"}}
	if c := quizChoices(both, &both[0], "artist", 0); len(c) != 3 {
		t.Errorf("choices: %v", c)
	}
}

func TestPartyQuizPoints(t *testing.T) {
	now := time.Now()
	p := &party{guests: map[string]*partyGuest{"a": {name: "Anna"}, "b": {name: "Ben"}, "c": {name: "Cleo"}, "x": {name: "X", blocked: true}}}
	p.quiz = &partyQuiz{phase: quizReady, points: map[string]int{"x": 9999}, list: []quizQuestion{
		{right: 2, kind: "title", choices: []string{"1", "2", "3", "4"}, song: partySong{ID: 5, Title: "3"}}, {right: 0},
	}}
	q := p.quiz

	q.answer("a", 1, 2, now)
	q.next(now)
	q.next(now)

	// Ben's phone got the question 3 seconds late: that isn't his fault.
	p.quizState("a", now)
	p.quizState("b", now.Add(3*time.Second))
	q.answer("a", 1, 2, now.Add(10*time.Second))
	q.answer("b", 1, 2, now.Add(8*time.Second))
	q.answer("b", 1, 2, now.Add(3*time.Second)) // the first one counts
	q.answer("c", 2, 2, now)                    // another question's
	q.answer("c", 1, 1, now)

	if s := p.quizState("a", now); s["right"] != nil || s["song"] != nil || s["file"] != nil || s["places"] != nil || s["mine"] != 2 {
		t.Errorf("a phone learns the answer: %v", s)
	}

	q.phase = quizShow

	s := p.quizState("a", now)
	if s["right"] != 2 || s["points"] != 750 {
		t.Errorf("shown: %v", s)
	}

	places := p.places()
	if len(places) != 3 || places[0].Name != "Ben" || places[0].Points != 875 || places[2].Points != 0 || places[2].Place != 3 {
		t.Errorf("places: %+v", places)
	}

	q.next(now)
	q.answer("a", 2, 0, now.Add(quizTime+2*time.Second))

	if len(q.answers) != 0 {
		t.Error("an answer after the time")
	}

	q.phase = quizShow
	q.next(now)

	if q.phase != quizEnd || p.quizState("a", now)["me"].(quizPlace).Place != 2 {
		t.Errorf("the end: %v", p.quizState("a", now))
	}
}

// TestPartyQuiz plays a round over the handlers.
func TestPartyQuiz(t *testing.T) {
	f := newPartyFixture(t)
	f.r.POST("/library/party/quiz", func(c *gin.Context) { c.Set("session", f.host) }, HandlePartyQuiz)
	f.r.POST("/party/:token/answer", HandlePartyAnswer)
	f.start(partyOfM)

	anna := f.guest("Anna")
	quiz := func(body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		f.r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/library/party/quiz", strings.NewReader(fmt.Sprintf(`{"token":%q,%s}`, f.token, body))))

		var d struct{ Quiz map[string]any }

		_ = json.Unmarshal(w.Body.Bytes(), &d)

		return w.Code, d.Quiz
	}

	if err := database.ExecNErr("update dbalbums set year = 0"); err != nil {
		t.Fatal(err)
	}

	// Four titles are enough (one from its file name); three aren't.
	if code, _ := quiz(`"do":"start","rounds":5,"ids":[31,32,33]`); code != http.StatusBadRequest {
		t.Errorf("a quiz of three songs: %d", code)
	}

	if code, q := quiz(`"do":"start","rounds":5`); code != http.StatusOK || q["phase"] != quizReady || q["rounds"] != 4.0 || q["next"] == nil {
		t.Fatalf("start: %d %v", code, q)
	}

	anna("state")

	if _, q := quiz(`"do":"next"`); q["phase"] != quizAsk || q["file"] == nil || q["players"] != 1.0 {
		t.Errorf("asked: %v", q)
	}

	anna("answer", "round", "1", "choice", "0")

	if _, q := quiz(`"do":"show"`); q["phase"] != quizShow || q["answered"] != 1.0 || len(q["places"].([]any)) != 1 {
		t.Errorf("shown: %v", q)
	}

	if _, q := quiz(`"do":"stop"`); q != nil {
		t.Errorf("stopped: %v", q)
	}
}
