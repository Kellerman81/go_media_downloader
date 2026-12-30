package api

import (
	"cmp"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// The music quiz of a party: the party screen plays the middle of a song,
// the guests pick one of four answers on their phones. The host's player
// drives it from question to question (HandlePartyQuiz); the right answer
// reaches the phones only once a question is over.

const (
	quizTime  = 20 * time.Second
	quizGrace = 1500 * time.Millisecond // an answer on its way counts
	quizMax   = 20                      // questions
)

// The phases of a quiz.
const (
	quizReady = "ready"
	quizAsk   = "ask"
	quizShow  = "show"
	quizEnd   = "end"
)

type quizQuestion struct {
	song    partySong
	kind    string // title, artist or year
	choices []string
	right   int
}

type quizAnswer struct{ choice, points int }

type partyQuiz struct {
	list    []quizQuestion
	at      int
	phase   string
	asked   time.Time
	first   map[string]time.Time // when a guest's phone got the question
	answers map[string]quizAnswer
	points  map[string]int // of everyone who answered once
}

// makeQuiz makes up to rounds questions of the songs, which come in random
// order.
func makeQuiz(songs []partySong, rounds, thisYear int) []quizQuestion {
	out := make([]quizQuestion, 0, rounds)
	kinds := []string{"title", "artist", "title", "year"}

	for i := range songs {
		if len(out) == rounds {
			break
		}

		s := &songs[i]
		if s.run > 0 && s.run < 40 {
			continue
		}

		for k := range kinds {
			kind := kinds[(len(out)+k)%len(kinds)]

			choices := quizChoices(songs, s, kind, thisYear)
			if len(choices) < 4 {
				continue
			}

			right := choices[0]

			if kind == "year" {
				slices.Sort(choices)
			} else {
				rand.Shuffle(len(choices), func(a, b int) { choices[a], choices[b] = choices[b], choices[a] })
			}

			out = append(out, quizQuestion{song: *s, kind: kind, choices: choices, right: slices.Index(choices, right)})

			break
		}
	}

	return out
}

// quizChoices are the right answer, first, and three wrong ones; fewer when
// there are none.
func quizChoices(songs []partySong, s *partySong, kind string, thisYear int) []string {
	if kind == "year" {
		if s.year < 1900 || s.year > thisYear {
			return nil
		}

		out := []string{strconv.Itoa(s.year)}

		for _, d := range rand.Perm(21) {
			if y := s.year + d - 10; d != 10 && y <= thisYear && len(out) < 4 {
				out = append(out, strconv.Itoa(y))
			}
		}

		return out
	}

	value := func(x *partySong) string {
		if kind == "artist" {
			return x.Artist
		}

		return x.Title
	}

	if s.Artist == "" || value(s) == "" {
		return nil
	}

	out := []string{value(s)}
	add := func(x *partySong) {
		v := value(x)
		// "Band" and "Band feat. Singer" would both be right.
		if v == "" || len(out) == 4 ||
			slices.ContainsFunc(out, func(o string) bool { return logger.ContainsI(o, v) || logger.ContainsI(v, o) }) {
			return
		}

		out = append(out, v)
	}

	order := rand.Perm(len(songs))

	// Other songs of the same artist are the harder wrong titles.
	if kind == "title" {
		for _, i := range order {
			if strings.EqualFold(songs[i].Artist, s.Artist) {
				add(&songs[i])
			}
		}
	}

	for _, i := range order {
		add(&songs[i])
	}

	return out
}

// quizSongs are songs for a quiz in random order: of the files (the running
// playlist), or of all the party's music.
func (s *partySettings) quizSongs(acc *userAccess, ids []uint) []partySong {
	if len(ids) == 0 {
		// Random ids first: sorting the whole query by chance looks up the
		// artist of every song there is.
		ids = database.GetrowsN[uint](false, 200, "select id from album_files order by random() limit 200")
	}

	// The files' tags are read for the artists: 200 songs are plenty.
	rand.Shuffle(len(ids), func(a, b int) { ids[a], ids[b] = ids[b], ids[a] })
	ids = ids[:min(len(ids), 200)]

	if len(ids) == 0 {
		return nil
	}

	list := make([]string, len(ids))
	for i := range ids {
		list[i] = strconv.FormatUint(uint64(ids[i]), 10)
	}

	out := s.find(acc, jfQuery{
		Cond: logger.JoinStrings(" AND x.id IN (", strings.Join(list, ","), ")"), Limit: len(ids),
	})
	rand.Shuffle(len(out), func(a, b int) { out[a], out[b] = out[b], out[a] })

	return out
}

// next asks the next question, or ends the quiz after the last one.
func (q *partyQuiz) next(now time.Time) {
	switch q.phase {
	case quizReady:
	case quizShow:
		q.at++
	default:
		return
	}

	if q.at >= len(q.list) {
		q.at, q.phase = len(q.list)-1, quizEnd

		return
	}

	q.phase, q.asked = quizAsk, now
	q.first, q.answers = make(map[string]time.Time), make(map[string]quizAnswer)
}

// answer takes a guest's answer: the faster, the more points, counted from
// when the phone had the question.
func (q *partyQuiz) answer(secret string, round, choice int, now time.Time) {
	if q.phase != quizAsk || round != q.at+1 || choice < 0 || choice > 3 || now.Sub(q.asked) > quizTime+quizGrace {
		return
	}

	if _, ok := q.answers[secret]; ok {
		return
	}

	a := quizAnswer{choice: choice}

	if choice == q.list[q.at].right {
		first, ok := q.first[secret]
		if !ok {
			first = q.asked
		}

		a.points = 500 + int(500*max(0, 1-now.Sub(first).Seconds()/quizTime.Seconds()))
	}

	q.answers[secret] = a
	q.points[secret] += a.points
}

type quizPlace struct {
	Name   string `json:"name"`
	Points int    `json:"points"`
	Place  int    `json:"place"`

	secret string
}

// places is the ranking; equal points share a place.
func (p *party) places() []quizPlace {
	out := make([]quizPlace, 0, len(p.quiz.points))

	for secret, points := range p.quiz.points {
		if g := p.guests[secret]; g != nil && !g.blocked {
			out = append(out, quizPlace{Name: g.name, Points: points, secret: secret})
		}
	}

	slices.SortFunc(out, func(a, b quizPlace) int {
		return cmp.Or(cmp.Compare(b.Points, a.Points), strings.Compare(a.Name, b.Name))
	})

	for i := range out {
		out[i].Place = i + 1
		if i > 0 && out[i].Points == out[i-1].Points {
			out[i].Place = out[i-1].Place
		}
	}

	return out
}

// quizState is the quiz for a guest's phone, or for the host's party screen
// (secret ""); nil without one. While a question is open the phones get
// nothing that tells the answer.
func (p *party) quizState(secret string, now time.Time) gin.H {
	q := p.quiz
	if q == nil {
		return nil
	}

	this := &q.list[q.at]
	out := gin.H{"phase": q.phase, "round": q.at + 1, "rounds": len(q.list), "seconds": int(quizTime.Seconds())}

	if q.phase == quizAsk || q.phase == quizShow {
		out["kind"], out["choices"] = this.kind, this.choices
		out["left"] = max(0, (quizTime - now.Sub(q.asked)).Milliseconds())

		if a, ok := q.answers[secret]; ok {
			out["mine"], out["points"] = a.choice, a.points
		}
	}

	if q.phase == quizAsk && secret != "" {
		if _, ok := q.first[secret]; !ok {
			q.first[secret] = now
		}
	}

	if q.phase == quizShow {
		out["right"], out["song"] = this.right, this.song
	}

	if q.phase == quizShow || q.phase == quizEnd {
		places := p.places()
		out["places"] = places[:min(len(places), 10)]

		if i := slices.IndexFunc(places, func(x quizPlace) bool { return x.secret == secret }); i >= 0 {
			out["me"] = places[i]
		}
	}

	if secret != "" {
		return out
	}

	players := 0

	for s, g := range p.guests {
		if _, ok := q.answers[s]; ok || !g.blocked && now.Sub(g.seen) < 15*time.Second {
			players++
		}
	}

	out["players"], out["answered"] = players, len(q.answers)

	// The clip to play, and the next one to load meanwhile.
	switch {
	case q.phase == quizReady:
		out["next"] = this.song.ID
	case q.phase == quizShow && q.at+1 < len(q.list):
		out["next"] = q.list[q.at+1].song.ID
	}

	if q.phase == quizAsk {
		out["file"] = this.song.ID
	}

	return out
}

// HandlePartyQuiz is the host driving the quiz (POST /library/party/quiz):
// do = start (rounds; ids of the songs, none: all the party's music), next,
// show (the question is over) or stop.
func HandlePartyQuiz(c *gin.Context) {
	var in struct {
		Token  string `json:"token"`
		Do     string `json:"do"`
		Rounds int    `json:"rounds"`
		IDs    []uint `json:"ids"`
	}

	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	var list []quizQuestion

	if in.Do == "start" {
		var set partySettings

		acc := accessOf(c)

		parties.Lock()

		if p := partyByToken(in.Token, time.Now()); p != nil && p.acc.Name == acc.Name {
			set = p.set
		}

		parties.Unlock()

		list = makeQuiz(set.quizSongs(acc, in.IDs), max(1, min(in.Rounds, quizMax)), time.Now().Year())
		if len(set.Groups) > 0 && len(list) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": t("Not enough songs for a quiz: it needs at least four with a title and an artist."),
			})

			return
		}
	}

	partyHost(c, in.Token, func(p *party, now time.Time) {
		switch {
		case in.Do == "start":
			p.quiz = &partyQuiz{list: list, phase: quizReady, points: make(map[string]int)}
		case in.Do == "stop":
			p.quiz = nil
		case p.quiz == nil:
		case in.Do == "next":
			p.quiz.next(now)
		case in.Do == "show" && p.quiz.phase == quizAsk:
			p.quiz.phase = quizShow
		}
	})
}

// HandlePartyAnswer is a guest's answer (POST /party/:token/answer: round,
// choice).
func HandlePartyAnswer(c *gin.Context) {
	round, _ := strconv.Atoi(c.PostForm("round"))

	choice, err := strconv.Atoi(c.PostForm("choice"))
	if err != nil {
		choice = -1
	}

	partyGuestDo(c, false, func(p *party, secret string, g *partyGuest) {
		if p.quiz != nil && !g.blocked {
			p.quiz.answer(secret, round, choice, time.Now())
		}

		c.JSON(http.StatusOK, p.guestState(secret, g))
	})
}
