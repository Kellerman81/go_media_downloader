package suggest

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/metadata"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
)

// Titles to add (admin, suggestions_enabled): movies and series that
// aren't in the database yet, scored against everything that is (more for
// titles with files, played or rated well). Candidates come from the TMDB
// recommendations and similar titles saved with the metadata, from the
// local IMDb database (titles of the preferred genres) and from TMDB
// Discover (the favorite companies' and cast's other and upcoming titles).
// A run (Find) saves its result in config/suggestions.json.

// LibraryKinds are the kinds titles to add are found for.
var LibraryKinds = []string{"movie", "series"}

// Candidate is a title to add.
type Candidate struct {
	Kind     string   `json:"kind"`
	TMDB     int      `json:"tmdb,omitempty"`
	IMDb     string   `json:"imdb,omitempty"`
	TVDB     int      `json:"tvdb,omitempty"`
	Title    string   `json:"title"`
	Year     int      `json:"year,omitempty"`
	Rating   float64  `json:"rating,omitempty"`
	Poster   string   `json:"poster,omitempty"` // TMDB image path
	Upcoming bool     `json:"upcoming,omitempty"`
	Score    float64  `json:"score"`
	Reasons  []string `json:"reasons,omitempty"`
	Sources  []string `json:"sources,omitempty"` // related, imdb, company, cast, upcoming

	feats    Features
	related  float64  // the seeds' weight that recommend it
	recNames []string // titles that recommend it
	why      []string // the studios and cast it was discovered by
	known    bool     // feats came from TMDB details
}

// Key identifies a candidate (dismissed ones are kept by it).
func (c *Candidate) Key() string {
	if c.TMDB > 0 {
		return c.Kind + ":t" + strconv.Itoa(c.TMDB)
	}

	return c.Kind + ":i" + c.IMDb
}

// Run is the result of a run for a kind.
type Run struct {
	Updated      time.Time   `json:"updated"`
	Seeds        int         `json:"seeds"`
	TopGenres    []string    `json:"top_genres,omitempty"`
	TopPeople    []string    `json:"top_people,omitempty"`
	TopCompanies []string    `json:"top_companies,omitempty"`
	Companies    int         `json:"companies_loaded,omitempty"` // titles whose companies were loaded this run
	Items        []Candidate `json:"items"`
	Error        string      `json:"error,omitempty"`
}

// State is config/suggestions.json.
type State struct {
	Runs      map[string]*Run `json:"runs"`
	Dismissed []string        `json:"dismissed,omitempty"`
}

var stateMu sync.Mutex

func statePath() string { return filepath.Join("config", "suggestions.json") }

// LoadState reads the saved runs and dismissed titles.
func LoadState() State {
	stateMu.Lock()
	defer stateMu.Unlock()

	return loadState()
}

func loadState() State {
	s := State{Runs: map[string]*Run{}}

	if b, err := os.ReadFile(statePath()); err == nil {
		if err := json.Unmarshal(b, &s); err != nil {
			logger.Logtype("warn", 1).Err(err).Msg("suggestions.json not read")
		}
	}

	if s.Runs == nil {
		s.Runs = map[string]*Run{}
	}

	return s
}

func saveState(s *State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(statePath()), 0o755); err != nil {
		return err
	}

	return os.WriteFile(statePath(), b, 0o644)
}

// Dismiss hides a title from the suggestions for good.
func Dismiss(key string) error {
	stateMu.Lock()
	defer stateMu.Unlock()

	s := loadState()
	if !slices.Contains(s.Dismissed, key) {
		s.Dismissed = append(s.Dismissed, key)
	}

	for _, r := range s.Runs {
		r.Items = slices.DeleteFunc(r.Items, func(c Candidate) bool { return c.Key() == key })
	}

	return saveState(&s)
}

// Taken removes a title that was added from the saved suggestions.
func Taken(key string) {
	stateMu.Lock()
	defer stateMu.Unlock()

	s := loadState()
	for _, r := range s.Runs {
		r.Items = slices.DeleteFunc(r.Items, func(c Candidate) bool { return c.Key() == key })
	}

	if err := saveState(&s); err != nil {
		logger.Logtype("warn", 1).Err(err).Msg("suggestions.json not saved")
	}
}

var (
	runMu   sync.Mutex
	running bool
)

// Running reports whether a run is going on.
func Running() bool {
	runMu.Lock()
	defer runMu.Unlock()

	return running
}

var ErrRunning = errors.New("suggestions are being looked for already")

// Count is how many titles a run keeps per kind.
const Count = 60

func acquire() bool {
	runMu.Lock()
	defer runMu.Unlock()

	if running {
		return false
	}

	running = true

	return true
}

func release() {
	runMu.Lock()

	running = false
	runMu.Unlock()
}

// FindAll runs Find for every kind and saves the result (ErrRunning while
// another run is going on).
func FindAll(ctx context.Context) error {
	if !acquire() {
		return ErrRunning
	}

	defer release()

	return findAll(ctx)
}

// Start runs FindAll in the background (at most an hour).
func Start() error {
	if !acquire() {
		return ErrRunning
	}

	go func() {
		defer release()

		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		defer cancel()

		if err := findAll(ctx); err != nil {
			logger.Logtype("error", 0).Err(err).Msg("Suggestions")
		}
	}()

	return nil
}

func findAll(ctx context.Context) error {
	dismissed := LoadState().Dismissed
	runs := map[string]*Run{}

	for _, kind := range LibraryKinds {
		r, err := Find(ctx, kind, dismissed)
		if err != nil {
			r.Error = err.Error()
		}

		runs[kind] = r
	}

	stateMu.Lock()
	defer stateMu.Unlock()

	s := loadState()

	s.Runs = runs

	return saveState(&s)
}

// librarySQL are the queries of a kind's titles in the database.
type librarySQL struct {
	seeds   string // db_id, files (0/1): every row with a list entry
	plays   string // db_id, plays: of every account
	exclude string // tmdb, imdb, tvdb ids of the rows
}

var libraries = map[string]librarySQL{
	"movie": {
		seeds: "SELECT d.id AS db_id, EXISTS (SELECT 1 FROM movies e INNER JOIN movie_files f ON f.movie_id = e.id WHERE e.dbmovie_id = d.id) AS files " +
			"FROM dbmovies d WHERE EXISTS (SELECT 1 FROM movies e WHERE e.dbmovie_id = d.id)",
		plays: "SELECT e.dbmovie_id AS db_id, SUM(ph.plays) AS plays FROM play_history ph INNER JOIN movie_files f ON f.id = ph.file_id " +
			"INNER JOIN movies e ON e.id = f.movie_id WHERE ph.kind = 'movie' GROUP BY 1",
		exclude: "SELECT COALESCE(moviedb_id, 0) AS tmdb, COALESCE(imdb_id, '') AS imdb, 0 AS tvdb FROM dbmovies",
	},
	"series": {
		seeds: "SELECT d.id AS db_id, EXISTS (SELECT 1 FROM series e INNER JOIN serie_episode_files f ON f.serie_id = e.id WHERE e.dbserie_id = d.id) AS files " +
			"FROM dbseries d WHERE EXISTS (SELECT 1 FROM series e WHERE e.dbserie_id = d.id)",
		plays: "SELECT e.dbserie_id AS db_id, SUM(ph.plays) AS plays FROM play_history ph INNER JOIN serie_episode_files f ON f.id = ph.file_id " +
			"INNER JOIN series e ON e.id = f.serie_id WHERE ph.kind = 'episode' GROUP BY 1",
		exclude: "SELECT 0 AS tmdb, COALESCE(imdb_id, '') AS imdb, COALESCE(thetvdb_id, 0) AS tvdb FROM dbseries",
	},
}

// librarySeeds weighs every title of a kind in the database: 1, more with
// files and plays; rated ones by their average rating (a poorly rated
// title counts against its genres and people).
func librarySeeds(kind string) map[uint]float64 {
	q := libraries[kind]
	seeds := map[uint]float64{}

	for _, r := range database.StructscanT[struct {
		DbID  uint `db:"db_id"`
		Files bool `db:"files"`
	}](false, 0, q.seeds) {
		seeds[r.DbID] = 1
		if r.Files {
			seeds[r.DbID] += 0.5
		}
	}

	for _, r := range database.StructscanT[struct {
		DbID  uint `db:"db_id"`
		Plays int  `db:"plays"`
	}](false, 0, q.plays) {
		if _, ok := seeds[r.DbID]; ok {
			seeds[r.DbID] += 0.3 * math.Log1p(float64(r.Plays))
		}
	}

	for id, avg := range database.AverageRatings(kind) {
		if _, ok := seeds[id]; ok {
			seeds[id] = 1.5 * (avg - 2.5)
		}
	}

	return seeds
}

// exclusions are the ids of the titles in the database and dismissed ones.
type exclusions struct {
	tmdb map[int]bool
	imdb map[string]bool
	tvdb map[int]bool
	keys map[string]bool
}

func loadExclusions(kind string, dismissed []string) *exclusions {
	ex := &exclusions{
		tmdb: map[int]bool{},
		imdb: map[string]bool{},
		tvdb: map[int]bool{},
		keys: map[string]bool{},
	}

	for _, r := range database.StructscanT[struct {
		TMDB int    `db:"tmdb"`
		IMDb string `db:"imdb"`
		TVDB int    `db:"tvdb"`
	}](false, 0, libraries[kind].exclude) {
		ex.tmdb[r.TMDB] = r.TMDB > 0
		ex.imdb[r.IMDb] = r.IMDb != ""
		ex.tvdb[r.TVDB] = r.TVDB > 0
	}

	// Titles deleted with "don't add again".
	for _, id := range database.GetrowsN[string](false, 0, "SELECT ext_id FROM import_exclusions WHERE kind = ? AND ext_id != ''", kind) {
		if n, err := strconv.Atoi(id); err == nil {
			ex.tvdb[n] = true
		} else {
			ex.imdb[id] = true
		}
	}

	for _, k := range dismissed {
		ex.keys[k] = true
	}

	return ex
}

func (ex *exclusions) has(c *Candidate) bool {
	return ex.tmdb[c.TMDB] || ex.imdb[c.IMDb] || ex.tvdb[c.TVDB] || ex.keys[c.Key()] ||
		(c.TMDB > 0 && ex.keys[c.Kind+":i"+c.IMDb])
}

// Find looks for titles of a kind to add (dismissed: Candidate keys to
// leave out).
func Find(ctx context.Context, kind string, dismissed []string) (*Run, error) {
	run := &Run{Updated: time.Now()}

	tmdb := providers.GetTMDB()
	if tmdb != nil {
		run.Companies = backfillCompanies(ctx, kind, tmdb)
	}

	seeds := librarySeeds(kind)

	run.Seeds = len(seeds)

	if len(seeds) < 3 {
		return run, errors.New("too few titles in the database")
	}

	p := NewProfile()
	ids := make([]uint, 0, len(seeds))

	for id := range seeds {
		ids = append(ids, id)
	}

	feats := Load(kind, ids, p)
	for id, w := range seeds {
		p.Add(feats[id], w)
	}

	ex := loadExclusions(kind, dismissed)
	cands := map[string]*Candidate{}

	add := func(c *Candidate, source, reason string) {
		if ex.has(c) {
			return
		}

		key := c.Key()
		if old := cands[key]; old != nil {
			c = old
		} else {
			cands[key] = c
		}

		if !slices.Contains(c.Sources, source) {
			c.Sources = append(c.Sources, source)
		}

		if reason != "" && !slices.Contains(c.why, reason) {
			c.why = append(c.why, reason)
		}
	}

	relatedCandidates(kind, seeds, add)

	imdbCandidates(kind, p, add)

	if tmdb != nil {
		discoverCandidates(ctx, kind, tmdb, p, add)
	}

	run.TopGenres = p.TopGenres(6)

	for _, id := range p.TopPeople(6) {
		run.TopPeople = append(run.TopPeople, p.names["p"+strconv.Itoa(id)])
	}

	for _, id := range p.TopCompanies(6) {
		run.TopCompanies = append(run.TopCompanies, p.names["c"+strconv.Itoa(id)])
	}

	list := make([]*Candidate, 0, len(cands))
	for _, c := range cands {
		score(p, c)

		list = append(list, c)
	}

	byScore := func(a, b *Candidate) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), strings.Compare(a.Key(), b.Key()))
	}
	slices.SortFunc(list, byScore)

	list = pick(list)

	// These get their TMDB details: genres, cast and companies of the
	// recommended and discovered ones, poster and TMDB id of IMDb ones, the
	// ids that show whether the title is in the database after all.
	if tmdb != nil {
		for _, c := range list {
			if ctx.Err() != nil {
				break
			}

			enrich(ctx, tmdb, c)
			score(p, c)
		}

		list = slices.DeleteFunc(list, ex.has)
		slices.SortFunc(list, byScore)
	}

	run.Items = final(list)

	return run, ctx.Err()
}

// final takes Count titles (list sorted by score, a TMDB id once): first
// up to half from the recommended ones, a third from the IMDb ones and
// half from the discovered ones, then the best of the rest.
func final(list []*Candidate) []Candidate {
	quota := map[string]int{"related": Count / 2, "imdb": Count / 3, "discover": Count / 2}
	taken := make([]bool, len(list))
	seen := map[int]bool{}

	var out []Candidate

	take := func(i int) {
		c := list[i]

		taken[i] = true

		if c.TMDB > 0 && seen[c.TMDB] {
			return
		}

		seen[c.TMDB] = c.TMDB > 0
		out = append(out, *c)
	}

	for i, c := range list {
		if src := sourceOf(c); quota[src] > 0 && len(out) < Count {
			quota[src]--

			take(i)
		}
	}

	for i := range list {
		if !taken[i] && len(out) < Count {
			take(i)
		}
	}

	slices.SortStableFunc(out, func(a, b Candidate) int { return cmp.Compare(b.Score, a.Score) })

	return out
}

// sourceOf groups a candidate's sources for the quotas.
func sourceOf(c *Candidate) string {
	switch {
	case slices.Contains(c.Sources, "related"):
		return "related"
	case slices.Equal(c.Sources, []string{"imdb"}):
		return "imdb"
	}

	return "discover"
}

// pick keeps the best of each source (list sorted by score): the
// recommended titles, scored higher before their genres are known, would
// crowd out the IMDb ones.
func pick(list []*Candidate) []*Candidate {
	quota := map[string]int{"related": Count, "imdb": Count, "discover": Count}
	out := make([]*Candidate, 0, Count*3)

	for _, c := range list {
		if src := sourceOf(c); quota[src] > 0 {
			quota[src]--

			out = append(out, c)
		}
	}

	return out
}

// weightRelated is how much being recommended by the database's titles
// adds to a score.
const weightRelated = 1.0

// score scores a candidate: the profile's score of its features and how
// many of the database's titles recommend it.
func score(p *Profile, c *Candidate) {
	res := p.Score(&c.feats)

	c.Score = res.Score + weightRelated*min(math.Log1p(c.related)/math.Log(10), 1.5)
	if !c.known && c.related > 0 && len(c.feats.Genres) == 0 {
		// Unknown genres: average, not 0 (the details come for the best).
		c.Score += weightGenre * 0.1
	}

	reasons := slices.Clone(c.why)
	for _, r := range res.Reasons {
		if !slices.Contains(reasons, r) {
			reasons = append(reasons, r)
		}
	}

	if len(c.recNames) > 0 {
		reasons = append(reasons, "like "+strings.Join(c.recNames[:min(2, len(c.recNames))], ", "))
	}

	c.Reasons = reasons[:min(len(reasons), 5)]
}

// relatedCandidates are the recommended and similar titles of the
// database's titles that aren't in it, weighed by the titles recommending
// them.
func relatedCandidates(kind string, seeds map[uint]float64, add func(*Candidate, string, string)) {
	type rel struct {
		DbID   uint    `db:"db_id"`
		TMDB   int     `db:"tmdb_id"`
		Title  string  `db:"title"`
		Year   int     `db:"year"`
		Rating float64 `db:"rating"`
		Poster string  `db:"poster"`
	}

	byTMDB := map[int]*Candidate{}
	recs := map[int][]uint{}

	for _, r := range database.StructscanT[rel](false, 0,
		"SELECT db_id, tmdb_id, title, year, rating, poster FROM media_related WHERE kind = ?", kind) {
		c := byTMDB[r.TMDB]
		if c == nil {
			c = &Candidate{
				Kind:   kind,
				TMDB:   r.TMDB,
				Title:  r.Title,
				Year:   r.Year,
				Rating: r.Rating,
				Poster: r.Poster,
			}
			c.feats = Features{Year: r.Year, Rating: r.Rating}
			byTMDB[r.TMDB] = c
		}

		if !slices.Contains(recs[r.TMDB], r.DbID) {
			recs[r.TMDB] = append(recs[r.TMDB], r.DbID)

			c.related += max(seeds[r.DbID], 0)
		}
	}

	list := make([]*Candidate, 0, len(byTMDB))
	for _, c := range byTMDB {
		list = append(list, c)
	}

	slices.SortFunc(list, func(a, b *Candidate) int {
		return cmp.Or(cmp.Compare(b.related, a.related), cmp.Compare(a.TMDB, b.TMDB))
	})

	// Most of them are recommended by one title only.
	for _, c := range list[:min(len(list), 300)] {
		ids := recs[c.TMDB]
		slices.SortFunc(ids, func(a, b uint) int { return cmp.Compare(seeds[b], seeds[a]) })

		for _, id := range ids[:min(len(ids), 2)] {
			if t := titleOf(kind, id); t != "" {
				c.recNames = append(c.recNames, t)
			}
		}

		add(c, "related", "")
	}
}

func titleOf(kind string, dbID uint) string {
	if kind == "series" {
		return database.Getdatarow[string](
			false,
			"SELECT seriename FROM dbseries WHERE id = ?",
			&dbID,
		)
	}

	return database.Getdatarow[string](false, "SELECT title FROM dbmovies WHERE id = ?", &dbID)
}

// imdbTypes are the IMDb title types of a kind.
var imdbTypes = map[string]string{
	"movie":  "'movie', 'tvMovie'",
	"series": "'tvSeries', 'tvMiniSeries'",
}

// imdbMinVotes is how many IMDb votes a title needs to be suggested.
const imdbMinVotes = 300

// imdbCandidates offers the IMDb titles of the kind (with imdbMinVotes)
// scored best by the profile; all of them set how common each genre is
// (Profile.SetBase).
func imdbCandidates(kind string, p *Profile, add func(*Candidate, string, string)) {
	if database.Getdb(true) == nil {
		return
	}

	votes := map[string][2]float64{}
	for _, r := range database.StructscanT[struct {
		TConst string  `db:"tconst"`
		Votes  int     `db:"num_votes"`
		Rating float64 `db:"average_rating"`
	}](true, 0, "SELECT tconst, num_votes, average_rating FROM imdb_ratings WHERE num_votes >= ?", imdbMinVotes) {
		votes[r.TConst] = [2]float64{float64(r.Votes), r.Rating}
	}

	if len(votes) == 0 {
		return
	}

	type title struct {
		TConst string `db:"tconst"`
		Type   string `db:"title_type"`
		Title  string `db:"primary_title"`
		Year   int    `db:"start_year"`
		Genres string `db:"genres"`
	}

	var (
		pool  []Features
		cands []*Candidate
	)

	for _, t := range database.StructscanT[title](true, 0,
		"SELECT tconst, title_type, primary_title, COALESCE(start_year, 0) AS start_year, COALESCE(genres, '') AS genres FROM imdb_titles "+
			"WHERE title_type IN ("+imdbTypes[kind]+") AND COALESCE(is_adult, 0) = 0 AND start_year >= 1930 "+
			"AND tconst IN (SELECT tconst FROM imdb_ratings WHERE num_votes >= ?)", imdbMinVotes) {
		v, ok := votes[t.TConst]
		if !ok {
			continue
		}

		f := Features{Genres: SplitGenres(t.Genres), Year: t.Year, Rating: v[1]}
		if t.Type == "tvMovie" {
			f.Genres = append(f.Genres, TVMovie)
		}

		pool = append(pool, f)

		c := &Candidate{
			Kind:   kind,
			IMDb:   t.TConst,
			Title:  t.Title,
			Year:   t.Year,
			Rating: v[1],
			feats:  f,
		}

		c.related = v[0] // the votes, for now
		cands = append(cands, c)
	}

	p.SetBase(pool)

	for _, c := range cands {
		// The votes only decide between equals.
		c.Score = p.Score(&c.feats).Score + 0.05*math.Log10(c.related)
		c.related = 0
	}

	slices.SortFunc(cands, func(a, b *Candidate) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), strings.Compare(a.IMDb, b.IMDb))
	})

	for _, c := range cands[:min(len(cands), 200)] {
		c.Score = 0
		add(c, "imdb", "")
	}
}

// discoverCandidates asks TMDB Discover for the titles of the profile's
// top companies and (movies) cast, and their upcoming ones.
func discoverCandidates(
	ctx context.Context,
	kind string,
	tmdb discoverer,
	p *Profile,
	add func(*Candidate, string, string),
) {
	today := time.Now().Format("2006-01-02")
	dateField := map[string]string{"movie": "primary_release_date", "series": "first_air_date"}[kind]

	ask := func(params, source, reason string) {
		if ctx.Err() != nil {
			return
		}

		for _, c := range discover(ctx, tmdb, kind, params) {
			src := source
			if c.Upcoming {
				src = "upcoming"
			}

			add(c, src, reason)
		}
	}

	companies := p.TopCompanies(5)
	for _, id := range companies {
		ask(
			"with_companies="+strconv.Itoa(id)+"&sort_by=popularity.desc",
			"company",
			p.names["c"+strconv.Itoa(id)],
		)
	}

	people := p.TopPeople(5)
	if kind == "movie" {
		for _, id := range people {
			ask(
				"with_cast="+strconv.Itoa(id)+"&sort_by=popularity.desc",
				"cast",
				p.names["p"+strconv.Itoa(id)],
			)
		}
	}

	if len(companies) > 0 {
		ask(
			"with_companies="+joinInts(
				companies,
				"|",
			)+"&"+dateField+".gte="+today+"&sort_by=popularity.desc",
			"upcoming",
			"",
		)
	}

	if kind == "movie" && len(people) > 0 {
		ask(
			"with_cast="+joinInts(
				people,
				"|",
			)+"&"+dateField+".gte="+today+"&sort_by=popularity.desc",
			"upcoming",
			"",
		)
	}
}

func joinInts(ids []int, sep string) string {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = strconv.Itoa(id)
	}

	return strings.Join(s, sep)
}

// discoverer is the part of the TMDB provider a run uses.
type discoverer interface {
	DiscoverMovies(
		ctx context.Context,
		params string,
		page int,
	) (*apiexternal_v2.PopularMoviesResponse, error)
	DiscoverTV(
		ctx context.Context,
		params string,
		page int,
	) (*apiexternal_v2.PopularSeriesResponse, error)
	GetMovieByID(ctx context.Context, id int) (*apiexternal_v2.MovieDetails, error)
	GetSeriesByID(ctx context.Context, id int) (*apiexternal_v2.SeriesDetails, error)
	FindMovieByIMDbID(ctx context.Context, imdbID string) (*apiexternal_v2.FindByIMDbResult, error)
	FindSeriesByIMDbID(ctx context.Context, imdbID string) (*apiexternal_v2.FindByIMDbResult, error)
	FindSeriesByTVDbID(ctx context.Context, tvdbID int) (*apiexternal_v2.SeriesDetails, error)
}

// discover is one page of TMDB Discover as candidates.
func discover(ctx context.Context, tmdb discoverer, kind, params string) []*Candidate {
	now := time.Now()

	var out []*Candidate

	if kind == "movie" {
		r, err := tmdb.DiscoverMovies(ctx, params, 1)
		if err != nil || r == nil {
			return nil
		}

		for _, m := range r.Results {
			c := &Candidate{
				Kind:   kind,
				TMDB:   m.ID,
				Title:  m.Title,
				Year:   yearOf(m.ReleaseDate),
				Rating: m.VoteAverage,
				Poster: m.PosterPath,
			}

			c.Upcoming = m.ReleaseDate.IsZero() || m.ReleaseDate.After(now)
			c.feats = Features{Year: c.Year, Rating: m.VoteAverage}
			out = append(out, c)
		}

		return out
	}

	r, err := tmdb.DiscoverTV(ctx, params, 1)
	if err != nil || r == nil {
		return nil
	}

	for _, s := range r.Results {
		c := &Candidate{
			Kind:   kind,
			TMDB:   s.ID,
			Title:  s.Name,
			Year:   yearOf(s.FirstAirDate),
			Rating: s.VoteAverage,
			Poster: s.PosterPath,
		}

		c.Upcoming = s.FirstAirDate.IsZero() || s.FirstAirDate.After(now)
		c.feats = Features{Year: c.Year, Rating: s.VoteAverage}
		out = append(out, c)
	}

	return out
}

func yearOf(t time.Time) int {
	if t.IsZero() {
		return 0
	}

	return t.Year()
}

// enrich completes a candidate from its TMDB details: ids, genres, cast,
// companies and poster.
func enrich(ctx context.Context, tmdb discoverer, c *Candidate) {
	if c.TMDB == 0 && c.IMDb != "" {
		var (
			r   *apiexternal_v2.FindByIMDbResult
			err error
		)

		if c.Kind == "movie" {
			r, err = tmdb.FindMovieByIMDbID(ctx, c.IMDb)
		} else {
			r, err = tmdb.FindSeriesByIMDbID(ctx, c.IMDb)
		}

		if err != nil || r == nil {
			return
		}

		switch {
		case c.Kind == "movie" && len(r.MovieResults) > 0:
			c.TMDB, c.Poster = r.MovieResults[0].ID, r.MovieResults[0].PosterPath
		case c.Kind == "series" && len(r.TVResults) > 0:
			c.TMDB, c.Poster = r.TVResults[0].ID, r.TVResults[0].PosterPath
		}
	}

	if c.TMDB == 0 || c.known {
		return
	}

	var (
		genres    []apiexternal_v2.Genre
		credits   *apiexternal_v2.Credits
		companies []apiexternal_v2.ProductionCompany
	)

	if c.Kind == "movie" {
		d, err := tmdb.GetMovieByID(ctx, c.TMDB)
		if err != nil || d == nil {
			return
		}

		c.IMDb, genres, credits, companies = d.IMDbID, d.Genres, d.Credits, d.ProductionCompanies
		c.feats.Language = Language(d.OriginalLanguage)
		c.Upcoming = c.Upcoming || d.ReleaseDate.IsZero() || d.ReleaseDate.After(time.Now())
	} else {
		d, err := tmdb.GetSeriesByID(ctx, c.TMDB)
		if err != nil || d == nil {
			return
		}

		c.IMDb, c.TVDB, genres, credits, companies = d.IMDbID, d.TVDbID, d.Genres, d.Credits, d.ProductionCompanies
		c.feats.Language = Language(d.OriginalLanguage)
	}

	c.known = true

	// IMDb titles keep their genres (TV Movie from the title type).
	if !slices.Contains(c.Sources, "imdb") {
		c.feats.Genres = nil

		for _, g := range genres {
			c.feats.Genres = append(c.feats.Genres, imdbGenre(g.Name))
		}
	}

	if credits != nil {
		for _, m := range credits.Cast[:min(len(credits.Cast), CastPositions)] {
			c.feats.People = append(c.feats.People, m.ID)
		}
	}

	for _, co := range companies {
		c.feats.Companies = append(c.feats.Companies, co.ID)
	}
}

// imdbGenre is the IMDb name of a TMDB genre (the database's genres come
// from IMDb).
func imdbGenre(g string) string {
	switch g {
	case "Science Fiction", "Sci-Fi & Fantasy":
		return "Sci-Fi"
	case "Action & Adventure":
		return "Action"
	case "War & Politics":
		return "War"
	case "Kids":
		return "Family"
	case "Soap":
		return "Drama"
	}

	return g
}

// backfillLimit is how many titles a run loads the companies of: those
// saved before companies were (the metadata refresh fills them as well).
const backfillLimit = 1000

// backfillCompanies loads the TMDB companies of titles without any.
func backfillCompanies(ctx context.Context, kind string, tmdb discoverer) int {
	type row struct {
		ID  uint `db:"id"`
		Ext int  `db:"ext"`
	}

	q := "SELECT id, moviedb_id AS ext FROM dbmovies d WHERE moviedb_id > 0"
	if kind == "series" {
		q = "SELECT id, thetvdb_id AS ext FROM dbseries d WHERE thetvdb_id > 0"
	}

	rows := database.StructscanT[row](
		false,
		backfillLimit,
		q+" AND NOT EXISTS (SELECT 1 FROM media_companies mc WHERE mc.kind = ? AND mc.db_id = d.id) ORDER BY RANDOM() LIMIT ?",
		kind,
		backfillLimit,
	)

	n := 0

	for _, r := range rows {
		if ctx.Err() != nil {
			break
		}

		var companies []database.MediaCompany

		if kind == "movie" {
			d, err := tmdb.GetMovieByID(ctx, r.Ext)
			if err != nil || d == nil {
				continue
			}

			companies = metadata.CompaniesFrom(d.ProductionCompanies, nil)
		} else {
			d, err := tmdb.FindSeriesByTVDbID(ctx, r.Ext)
			if err != nil || d == nil {
				continue
			}

			companies = metadata.CompaniesFrom(d.ProductionCompanies, d.Networks)
		}

		if err := database.SaveMediaCompanies(kind, r.ID, companies); err == nil {
			n++
		}
	}

	return n
}
