package searcher

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/newznab"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/downloader"
	"github.com/Kellerman81/go_media_downloader/pkg/main/downloadstate"
	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype"
	_ "github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/audiobooks" // Register audiobook handler
	_ "github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/books"      // Register book handler
	_ "github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/comics"     // Register comic handler
	_ "github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/movies"     // Register movie handler
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/mtstrings"
	_ "github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/music" // Register music handler
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser"
	"github.com/Kellerman81/go_media_downloader/pkg/main/parser_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/pool"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/Kellerman81/go_media_downloader/pkg/main/syncops"
	"github.com/Kellerman81/go_media_downloader/pkg/main/worker"
	"github.com/alitto/pond/v2"
)

// ConfigSearcher is a struct containing configuration and search results.
type ConfigSearcher struct {
	// Dl contains the search results
	Raw apiexternal_v2.NzbSlice
	// Denied is a slice containing denied apiexternal_v2.Nzbwithprio results
	Denied []apiexternal_v2.Nzbwithprio
	// Accepted is a slice containing accepted apiexternal_v2.Nzbwithprio results
	Accepted []apiexternal_v2.Nzbwithprio
	// searchActionType is a string indicating the search action type
	searchActionType string // missing,upgrade,rss
	Done             int32  // atomic flag: 0 = false, 1 = true
	// isArtistAuthorSearch indicates this is an artist/author-based search
	// which should always use getmediadatarss for result processing
	isArtistAuthorSearch bool
	// isSeasonSearch indicates this is a season or date-series name search
	// (searchTypeSeason or searchTypeSeasonDate) that should use getmediadatarss
	isSeasonSearch bool
	// searchTitles are the titles chosen for a manual search
	// (SetSearchTitles): they replace the title and alternate title queries.
	searchTitles []string
	// allTitles: search the title and all alternate titles after the ID
	// search (SetSearchAllTitles), e.g. for many entries at once.
	allTitles bool
	// Cfgp is a pointer to a MediaTypeConfig
	Cfgp *config.MediaTypeConfig
	// Quality is a pointer to a QualityConfig
	Quality *config.QualityConfig

	indexerConfigMap map[string]int // Cache for indexer config lookups

	// Optimization: Maps for O(1) duplicate checking
	downloadedMap   map[uint]struct{}   // O(1) lookup for downloaded items
	processedURLs   map[string]struct{} // O(1) lookup for processed URLs
	processedTitles map[string]struct{} // O(1) lookup for processed titles
	// processedNorm dedupes the same release listed by multiple indexers:
	// keyed by lowercased title + size bucket, so case or indexer differences
	// don't cause the same release to be parsed twice.
	processedNorm map[string]struct{}
}

type searchParams struct {
	e               apiexternal_v2.Nzbwithprio
	sourcealttitles []syncops.DbstaticTwoStringOneInt
	season          string
	searchtype      int
	thetvdbid       int
	mediaid         uint
	useseason       bool
	titlesearch     bool
}

const (
	skippedstr           = "Skipped"
	searchTypeMissing    = 1
	searchTypeRSS        = 2
	searchTypeSeason     = 3
	searchTypeSeasonDate = 4

	// Optimized buffer sizes for better memory management.
	defaultRawCapacity      = 100 // Start small, grow dynamically (was 8000)
	defaultDeniedCapacity   = 500 // Pre-allocate reasonable size
	defaultAcceptedCapacity = 50  // Most searches return fewer results
	defaultDownloadedCap    = 100 // For downloaded ID tracking
	defaultProcessedCap     = 200 // For URL/title duplicate tracking

	// Pool sizes.
	searcherPoolSize = 10
	paramPoolSize    = 5
)

var (
	strRegexEmpty                      = "regex_template empty"
	strMinutes                         = "Minutes"
	strIdentifier                      = "identifier"
	strCheckedFor                      = "checked for"
	strTitlesearch                     = "titlesearch"
	strRejectedby                      = "rejected by"
	strMediaid                         = "Media ID"
	episodePrefixes                    = [4]string{"", logger.StrSpace, "0", " 0"}
	errOther                           = errors.New("other error")
	errSearchvarEmpty                  = errors.New("searchvar empty")
	errSearchIDEmpty                   = errors.New("search id empty")
	errSearchQualityEmpty              = errors.New("search quality empty")
	errRegexEmpty                      = errors.New("regex template empty")
	errQualityConfigNotFoundForIndexer = errors.New("quality configuration not found for indexer")
	plsearcher                         pool.Poolobj[ConfigSearcher]
	plsearchparam                      pool.Poolobj[searchParams]
)

// clearNzbSlice efficiently clears the contents of an Nzbwithprio slice by resetting
// AdditionalReason to nil and clearing the Episodes and Languages maps for each element.
// This helps prepare the slice for reuse without reallocating memory.
func clearNzbSlice(slice []apiexternal_v2.Nzbwithprio) {
	for sliceIndex := range slice {
		slice[sliceIndex].AdditionalReason = nil
		clear(slice[sliceIndex].Info.Episodes)
		clear(slice[sliceIndex].Info.Languages)
	}
}

// reset clears and resets the ConfigSearcher's internal state, efficiently resetting search-related slices
// and preparing the searcher for a new search operation. It zeroes out the search action type,
// marks the search as not done, and clears the Denied, Accepted, and Raw result arrays.
//
// Optimized: Uses Go 1.21+ clear() builtin for maps which is more efficient than
// manual delete loops as it can reset the map in a single operation.
func (s *ConfigSearcher) reset() {
	s.searchActionType = ""
	s.isArtistAuthorSearch = false
	s.isSeasonSearch = false
	s.searchTitles = nil
	s.allTitles = false
	// Clear config references so a pooled searcher can never carry a stale
	// quality profile into its next use (NewSearcher only overwrites Quality
	// when the caller provides one).
	s.Quality = nil
	atomic.StoreInt32(&s.Done, 0)

	// Clear slices efficiently - reset internal references before truncating
	clearNzbSlice(s.Denied)
	clearNzbSlice(s.Accepted)
	clearNzbSlice(s.Raw.Arr)

	s.Denied = s.Denied[:0]
	s.Accepted = s.Accepted[:0]
	s.Raw.Arr = s.Raw.Arr[:0]

	// Clear optimization maps for reuse using Go 1.21+ clear() builtin
	// This is more efficient than manual delete loops
	clear(s.downloadedMap)
	clear(s.processedURLs)
	clear(s.processedTitles)
	clear(s.processedNorm)
	clear(s.indexerConfigMap)
}

// Init initializes the searcher subsystem by setting up object pools for efficient
// memory management during search operations. It creates two pools:
//   - plsearchparam: Pool for searchParams structs used in search operations
//   - plsearcher: Pool for ConfigSearcher instances with pre-allocated buffers
//
// The ConfigSearcher pool is pre-configured with optimized buffer sizes for
// raw/denied/accepted result slices and the duplicate-tracking maps.
//
// This initialization reduces memory allocations during frequent search operations.
func Init() {
	plsearchparam.Init(200, paramPoolSize, nil, func(cs *searchParams) bool {
		*cs = searchParams{}
		return false
	})
	plsearcher.Init(200, searcherPoolSize, func(cs *ConfigSearcher) {
		cs.Raw.Arr = make([]apiexternal_v2.Nzbwithprio, 0, defaultRawCapacity)
		cs.Denied = make([]apiexternal_v2.Nzbwithprio, 0, defaultDeniedCapacity)
		cs.Accepted = make([]apiexternal_v2.Nzbwithprio, 0, defaultAcceptedCapacity)
		cs.indexerConfigMap = make(map[string]int, 10)

		// Initialize optimization maps for O(1) lookups
		cs.downloadedMap = make(map[uint]struct{}, defaultDownloadedCap)
		cs.processedURLs = make(map[string]struct{}, defaultProcessedCap)
		cs.processedTitles = make(map[string]struct{}, defaultProcessedCap)
		cs.processedNorm = make(map[string]struct{}, defaultProcessedCap)
	}, func(cs *ConfigSearcher) bool {
		cs.reset()

		return false
	})
}

// NewSearcher creates a new ConfigSearcher instance.
// It initializes the searcher with the given media type config,
// quality config, search action type, and media ID.
// If no quality config is provided but a media ID is given,
// it will look up the quality config for that media in the database.
// It gets a searcher instance from the pool and sets the configs,
// then returns the initialized searcher.
func NewSearcher(
	cfgp *config.MediaTypeConfig,
	quality *config.QualityConfig,
	searchActionType string,
	mediaid *uint,
) *ConfigSearcher {
	s := plsearcher.Get()
	if s == nil {
		// Pool exhausted, create new instance with optimized allocations
		s = &ConfigSearcher{
			Raw: apiexternal_v2.NzbSlice{
				Arr: make([]apiexternal_v2.Nzbwithprio, 0, defaultRawCapacity),
			},
			Denied:           make([]apiexternal_v2.Nzbwithprio, 0, defaultDeniedCapacity),
			Accepted:         make([]apiexternal_v2.Nzbwithprio, 0, defaultAcceptedCapacity),
			indexerConfigMap: make(map[string]int, 10),
			downloadedMap:    make(map[uint]struct{}, defaultDownloadedCap),
			processedURLs:    make(map[string]struct{}, defaultProcessedCap),
			processedTitles:  make(map[string]struct{}, defaultProcessedCap),
			processedNorm:    make(map[string]struct{}, defaultProcessedCap),
		}
	}

	s.Cfgp = cfgp
	s.searchActionType = searchActionType

	if quality != nil {
		s.Quality = quality
	} else if mediaid != nil {
		s.Quality = database.GetMediaQualityConfig(cfgp, mediaid)
	}

	return s
}

// SetSearchAllTitles makes the search query the title and every alternate
// title after the ID search (titles whose words another one already
// covers are left out).
func (s *ConfigSearcher) SetSearchAllTitles(all bool) {
	s.allTitles = all
}

// allSearchTitles are the title and the alternate titles, without those
// whose words an earlier one already covers.
func allSearchTitles(title string, alts []syncops.DbstaticTwoStringOneInt) []string {
	out := make([]string, 0, len(alts)+1)
	sets := make([][]string, 0, len(alts)+1)

	add := func(t string) {
		logger.StringRemoveAllRunesP(&t, '&', '(', ')')

		if t = strings.Join(strings.Fields(t), " "); t == "" {
			return
		}

		words := titleToWordSet(t)
		if isWordSetRedundant(words, sets) {
			return
		}

		sets = append(sets, words)
		out = append(out, t)
	}

	add(title)

	for i := range alts {
		add(alts[i].Str1)
	}

	return out
}

// SetSearchTitles sets the titles a manual search queries after the ID
// search, instead of the title and the alternate titles; empty ones are
// left out.
func (s *ConfigSearcher) SetSearchTitles(titles []string) {
	s.searchTitles = s.searchTitles[:0]

	for i := range titles {
		if t := strings.TrimSpace(titles[i]); t != "" {
			s.searchTitles = append(s.searchTitles, t)
		}
	}
}

// MediaSearch searches indexers for the given media entry (movie or TV episode)
// using the configured quality profile. It handles filling search variables,
// executing searches across enabled indexers, parsing results, and optionally
// downloading accepted entries. Returns the search results and error if any.
func (s *ConfigSearcher) MediaSearch(
	ctx context.Context,
	cfgp *config.MediaTypeConfig,
	mediaid uint,
	titlesearch, downloadentries, autoclose bool,
) error {
	if s == nil {
		logger.Logtype("error", 0).
			Uint(logger.StrID, mediaid).
			Err(errSearchvarEmpty).
			Msg("Media Search Failed")

		return errSearchvarEmpty
	}

	if autoclose {
		defer s.Close()
	}

	if err := logger.CheckContextEnded(ctx); err != nil {
		return err
	}

	if cfgp == nil {
		logger.Logtype("error", 0).
			Uint(logger.StrID, mediaid).
			Err(logger.ErrCfgpNotFound).
			Msg("Media Search Failed")

		return logger.ErrCfgpNotFound
	}

	if mediaid == 0 {
		logger.Logtype("error", 0).
			Uint(logger.StrID, mediaid).
			Err(errSearchIDEmpty).
			Msg("Media Search Failed")

		return errSearchIDEmpty
	}

	p := plsearchparam.Get()
	defer plsearchparam.Put(p)

	p.mediaid = mediaid
	p.titlesearch = titlesearch || len(s.searchTitles) > 0 || s.allTitles
	p.searchtype = searchTypeMissing

	handler := mediatype.Get(cfgp.IsType)
	if handler == nil {
		return logger.ErrNotFound
	}

	err := handler.FillSearchVar(&p.e, mediaid)
	if err != nil {
		if !errors.Is(err, logger.ErrDisabled) && !errors.Is(err, logger.ErrToWait) {
			logger.Logtype("error", 0).
				Uint(logger.StrID, mediaid).
				Uint("Search Type", cfgp.IsType).
				Err(err).
				Msg("Media Search Failed")

			return err
		}

		return nil
	}

	s.setQualityConfig(&p.e.Quality)

	// wait_for_home_release: a scheduled search of a movie waits for its
	// digital or disc release.
	if downloadentries && cfgp.IsType == config.MediaTypeMovie && s.Quality != nil &&
		s.Quality.WaitForHomeRelease {
		if from, wait := homeReleaseWait(&p.e.Dbid, s.Quality, time.Now()); wait {
			logger.Logtype("debug", 0).
				Uint(logger.StrID, mediaid).
				Str("from", from.Format("2006-01-02")).
				Msg("Skipped search - waiting for the home release (wait_for_home_release)")

			return nil
		}
	}

	nzbID := handler.GetNzbIDP(&p.e)

	// Use audio priority for audio types, video priority for video types
	if !mediatype.SupportsVideoFile(cfgp.IsType) {
		p.e.MinimumPriority, _ = GetpriobyfilesAudio(
			cfgp.IsType,
			nzbID,
			false,
			-1,
			s.Quality,
			false,
		)
	} else {
		p.e.MinimumPriority, _ = Getpriobyfiles(
			cfgp.IsType,
			nzbID,
			false,
			-1,
			s.Quality,
			false,
		)
	}

	var pendingOK bool

	p.e.MinimumPriority, pendingOK = withPending(cfgp.IsType, nzbID, p.e.MinimumPriority, s.Quality)
	if !pendingOK {
		logger.Logtype("debug", 0).
			Uint(logger.StrID, mediaid).
			Msg("Skipped search - download pending")

		return nil
	}

	p.e.Info.ListID = s.Cfgp.GetMediaListsEntryListID(p.e.Listname)

	s.searchActionType, err = getsearchtype(p.e.MinimumPriority, p.e.DontUpgrade, false)
	if err != nil {
		if !errors.Is(err, logger.ErrDisabled) && !errors.Is(err, logger.ErrToWait) {
			logger.Logtype("error", 0).
				Uint(logger.StrID, mediaid).
				Uint("Search Type", cfgp.IsType).
				Err(err).
				Msg("Media Search Failed")

			return err
		}

		return nil
	}

	if s.Quality == nil {
		logger.Logtype("error", 0).
			Uint(logger.StrID, mediaid).
			Str("Quality", p.e.Quality).
			Uint("Search Type", cfgp.IsType).
			Err(errSearchQualityEmpty).
			Msg("Media Search Quality Failed")

		return errSearchQualityEmpty
	}

	s.searchlog("info", "Search for media id", p)

	// logger.Logtype("debug", 1).Uint("mediaid", mediaid).Bool("titlesearch", titlesearch).Msg("Pre Alternative Titles")

	if p.titlesearch || s.Quality.BackupSearchForTitle || s.Quality.BackupSearchForAlternateTitle {
		p.sourcealttitles = database.GetDbstaticTwoStringOneInt(
			database.Getentryalternatetitlesdirect(&p.e.Dbid, s.Cfgp.IsType),
			p.e.Dbid,
		)
	}

	if s.allTitles && len(s.searchTitles) == 0 {
		s.searchTitles = allSearchTitles(p.e.WantedTitle, p.sourcealttitles)
	}

	// logger.Logtype("debug", 1).Uint("mediaid", mediaid).Msg("Pre searchindexers")
	s.searchindexers(ctx, false, p)

	// logger.Logtype("debug", 1).Uint("mediaid", mediaid).Msg("Post searchindexers")
	if atomic.LoadInt32(&s.Done) == 0 && len(s.Raw.Arr) == 0 {
		s.searchlog("warn", "All searches failed", p)

		return nil
	}

	database.ExecN(mtstrings.GetStringsMap(cfgp.IsType, logger.UpdateMediaLastscan), &p.mediaid)

	if len(s.Raw.Arr) > 0 {
		s.searchparse(&p.e, p.sourcealttitles)

		if downloadentries {
			s.Download()
		}

		if len(s.Accepted) >= 1 || len(s.Denied) >= 1 {
			s.searchlog("info", "Ended Search for media id", p)
		}
	}

	return nil
}

// executeSearch performs a search based on the search type specified in the search parameters.
// It supports different search types: missing media, RSS feed, and season search.
// Returns a boolean indicating whether the search was successful.
func (s *ConfigSearcher) executeSearch(
	ctx context.Context,
	p *searchParams,
	indcfg *config.IndexersConfig,
) error {
	switch p.searchtype {
	case searchTypeMissing:
		return s.searchnameid(ctx, p, indcfg)
	case searchTypeRSS:
		return s.handleRSSSearch(ctx, indcfg, p)
	case searchTypeSeason:
		return s.handleSeasonSearch(ctx, indcfg, p)
	case searchTypeSeasonDate:
		return s.handleSeasonDateSearch(ctx, indcfg, p)
	default:
		return nil
	}
}

// searchindexers searches the configured indexers for media content based on the provided search parameters.
// It submits search tasks to a worker pool and waits for them to complete. The function returns true if any of the
// indexer searches were successful, indicating that search results are available.
//
// The function checks the configured indexers and skips any that are not enabled or do not support RSS feeds
// if the search is for a user's RSS feed. It also skips indexers that have exceeded their API rate limit.
// For each enabled indexer, the function submits a search task to the worker pool, which can be one of three
// types: media search, RSS search, or RSS season search. The function returns true if any of the search tasks
// were successful.
func (s *ConfigSearcher) searchindexers(ctx context.Context, userss bool, p *searchParams) {
	if s.Quality == nil || len(s.Quality.IndexerCfg) == 0 {
		return
	}

	// Collect eligible indexers first (nil check before any field access),
	// then order them by historical success rate so healthy indexers are
	// queried first when the worker pool is saturated.
	indexers := make([]*config.IndexersConfig, 0, len(s.Quality.IndexerCfg))

	scheduled := worker.IsScheduled(ctx)

	indcfgs := s.Quality.IndexerCfg
	for indcfgIndex := range indcfgs {
		indcfg := indcfgs[indcfgIndex]
		if indcfg == nil || !indcfg.Searchable(userss) {
			continue
		}

		if indcfgIndex < len(s.Quality.Indexer) &&
			!s.Quality.Indexer[indcfgIndex].UsedBy(scheduled) {
			continue
		}

		if userss && !indcfg.Rssenabled {
			continue
		}

		if !userss && !indcfg.Enabled {
			continue
		}

		indexers = append(indexers, indcfg)
	}

	if len(indexers) == 0 {
		return
	}

	sortIndexersByHealth(indexers)

	var pl pond.TaskGroup

	if p.searchtype == searchTypeRSS {
		pl = worker.WorkerPoolIndexerRSS().NewGroupContext(ctx)
	} else {
		pl = worker.WorkerPoolIndexer().NewGroupContext(ctx)
	}

	atomic.StoreInt32(&s.Done, 0)

	for indexerIndex := range indexers {
		indcfg := indexers[indexerIndex]
		pl.Submit(func() {
			defer logger.HandlePanic()

			// Check rate limiter inside the pool to avoid blocking the main thread
			if providers.EnsureIndexer(indcfg).CheckFreeNonBlocking() != nil {
				logger.Logtype("debug", 2).
					Str(logger.StrIndexer, indcfg.Name).
					Str("quality", s.Quality.Name).
					Str("search_type", s.searchActionType).
					Msg("Skipping indexer - rate limited or circuit breaker open")

				return
			}

			// failed_indexer_block_time: an indexer that failed lately waits.
			if s.isIndexerBlocked(&indcfg.URL) {
				logger.Logtype("debug", 2).
					Str(logger.StrIndexer, indcfg.Name).
					Msg("Skipping indexer - failed within failed_indexer_block_time")

				return
			}

			err := s.executeSearch(ctx, p, indcfg)
			if err == nil {
				atomic.CompareAndSwapInt32(&s.Done, 0, 1)
			} else {
				recordIndexerFail(ctx, &indcfg.URL, err)
			}
		})
	}

	// logger.Logtype("debug", 1).Int("submitted_tasks", len(s.Quality.IndexerCfg)).Msg("Pre pl.Wait() in searchindexers")
	errjobs := pl.Wait()
	// logger.Logtype("debug", 1).Msg("Post pl.Wait() in searchindexers")
	if errjobs == nil {
		return
	}

	// Check if ALL indexers failed or just SOME
	if atomic.LoadInt32(&s.Done) == 0 {
		// All indexers failed
		logger.Logtype(logger.ErrorLevel(errjobs), 2).
			Str("search_type", s.searchActionType).
			Str("quality", s.Quality.Name).
			Err(errjobs).
			Msg("Failed to search indexers - all indexers failed")
	}
}

// searchnameid is a method of the ConfigSearcher struct that performs a search for a media item
// by its name or ID. It checks various conditions to determine the appropriate search method,
// such as whether to use a query search or a search by ID, and whether to search for a movie
// or a TV series. It also handles errors that may occur during the search and logs them.
// The method returns a boolean indicating whether the search was successful.
func (s *ConfigSearcher) searchnameid(
	ctx context.Context,
	p *searchParams,
	indcfg *config.IndexersConfig,
) error {
	logger.Logtype("debug", 3).
		Str(logger.StrIndexer, indcfg.Name).
		Str("quality", s.Quality.Name).
		Str("search_type", s.searchActionType).
		Msg("Starting media search")

	cats := s.Quality.QualityIndexerByQualityAndTemplate(indcfg)
	if cats == -1 {
		logger.Logtype("error", 3).
			Str(logger.StrIndexer, indcfg.Name).
			Str("quality", s.Quality.Name).
			Str("search_type", s.searchActionType).
			Msg("Quality configuration not found for indexer")

		return errQualityConfigNotFoundForIndexer
	}

	// Query-only media types (books, audiobooks, music) always use query search
	// as they don't have IMDB/TVDB IDs for ID-based search.
	// HasSearchID checks if the entry has a valid search ID for the media type.
	idsearch := mediatype.SupportsIDSearch(s.Cfgp.IsType) &&
		mediatype.HasSearchID(s.Cfgp.IsType, &p.e)
	usequerysearch := !idsearch

	// Collect this indexer's results in a goroutine-local slice so result-count
	// decisions (title fallback, first-found short-circuit) are per-indexer and
	// race-free; merged into s.Raw once at the end. Reading len(s.Raw.Arr) here
	// would race with sibling indexer goroutines appending concurrently.
	var local apiexternal_v2.NzbSlice

	var err error

	// altOnly: the ID search came back empty and only alternate titles
	// may be searched then (search_for_alternate_title_if_empty without
	// search_for_title_if_empty).
	altOnly := false

	// An indexer that can't search by the ID (its caps, or an earlier
	// "not supported" answer) is treated like an empty ID search: the
	// quality's title settings decide, otherwise it is skipped.
	if idsearch && !idSearchPossible(indcfg, s.Cfgp.IsType, p.e.NZB.Season, p.e.NZB.Episode) {
		idsearch = false

		title, alt := s.noIDTitleSearch(p)
		if !title && !alt {
			logger.Logtype("debug", 2).
				Str(logger.StrIndexer, indcfg.Name).
				Str("search_type", s.searchActionType).
				Msg("Skipping indexer - no ID search, and the quality searches no titles")

			return nil
		}

		usequerysearch, altOnly = true, alt
	}

	// ID-based search (more efficient)
	if idsearch {
		logger.Logtype("debug", 2).
			Str(logger.StrIndexer, indcfg.Name).
			Str("search_type", s.searchActionType).
			Msg("Using ID-based search strategy")

		err = s.performIDSearch(ctx, p, indcfg, cats, &local)

		if errors.Is(err, newznab.ErrUnsupportedQuery) {
			// The indexer has no ID search after all (its caps didn't say).
			setNoIDSearch(indcfg, s.Cfgp.IsType)
			logger.Logtype("info", 2).
				Str(logger.StrIndexer, indcfg.Name).
				Err(err).
				Msg("Indexer has no ID search: from now on the quality's title settings decide")

			err = nil
			usequerysearch, altOnly = s.noIDTitleSearch(p)
			usequerysearch = usequerysearch || altOnly
		} else if p.titlesearch {
			// "Search by ID and title": the titles too, whatever the ID
			// search found.
			usequerysearch = true
		} else if title, alt := idSearchFallback(s.Quality, len(local.Arr)); title || alt {
			// Fall back to the titles when the ID search found nothing.
			logger.Logtype("debug", 2).
				Str(logger.StrIndexer, indcfg.Name).
				Str("search_type", s.searchActionType).
				Bool("alternate_titles_only", alt).
				Msg("ID search returned no results, falling back to title search")

			usequerysearch, altOnly = true, alt
		}
	}

	// Title-based search
	if usequerysearch && (!s.Quality.CheckUntilFirstFound || len(local.Arr) == 0) {
		logger.Logtype("debug", 2).
			Str(logger.StrIndexer, indcfg.Name).
			Str("search_type", s.searchActionType).
			Msg("Using title-based search strategy")

		errsub := s.performTitleSearch(ctx, p, indcfg, cats, &local, altOnly)
		if err == nil && errsub != nil {
			err = errsub
		}
	}

	s.Raw.AddSlice(local.Arr)

	// Log search completion
	if err == nil {
		logger.Logtype("debug", 4).
			Str(logger.StrIndexer, indcfg.Name).
			Str("quality", s.Quality.Name).
			Str("search_type", s.searchActionType).
			Int("results", len(local.Arr)).
			Msg("Media search completed successfully")
	}

	return err
}

// noIDSearchSeen holds the indexers (url + media type) that answered an ID
// search with "not supported"; they are searched by title until a restart.
var noIDSearchSeen sync.Map

func noIDSearchKey(indcfg *config.IndexersConfig, isType uint) string {
	return logger.JoinStrings(indcfg.URL, "|", strconv.FormatUint(uint64(isType), 10))
}

func noIDSearch(indcfg *config.IndexersConfig, isType uint) bool {
	_, ok := noIDSearchSeen.Load(noIDSearchKey(indcfg, isType))

	return ok
}

func setNoIDSearch(indcfg *config.IndexersConfig, isType uint) {
	noIDSearchSeen.Store(noIDSearchKey(indcfg, isType), struct{}{})
}

// idSearchPossible: whether the indexer can run the ID search of the media
// type with every parameter it sends, by its caps (movie-search with
// imdbid; tv-search with tvdbid, and season / ep when the episode has them)
// and by no earlier "not supported" answer.
func idSearchPossible(indcfg *config.IndexersConfig, isType uint, season, episode string) bool {
	if noIDSearch(indcfg, isType) {
		return false
	}

	switch isType {
	case config.MediaTypeMovie:
		return providers.EnsureIndexer(indcfg).SupportsSearch("movie-search", "imdbid")
	case config.MediaTypeSeries:
		return tvSearchPossible(indcfg, season, episode)
	}

	return true
}

// tvSearchPossible: whether the indexer's tv-search takes tvdbid and, when
// given, season and ep. Without them the indexer would ignore the filter
// and answer with any episodes of the series.
func tvSearchPossible(indcfg *config.IndexersConfig, season, episode string) bool {
	idx := providers.EnsureIndexer(indcfg)

	return idx.SupportsSearch("tv-search", "tvdbid") &&
		(season == "" || idx.SupportsSearch("tv-search", "season")) &&
		(episode == "" || idx.SupportsSearch("tv-search", "ep"))
}

// noIDTitleSearch: what to search on an indexer without the ID search: the
// titles when the search asks for them, else what the quality does after
// an empty ID search.
func (s *ConfigSearcher) noIDTitleSearch(p *searchParams) (title, altOnly bool) {
	if p.titlesearch {
		return true, false
	}

	return idSearchFallback(s.Quality, 0)
}

// idSearchFallback: after an ID search with found results, whether to
// search the titles (search_for_title_if_empty) or only the alternate
// titles (search_for_alternate_title_if_empty, which needs
// backup_search_for_alternate_title).
func idSearchFallback(q *config.QualityConfig, found int) (title, altOnly bool) {
	switch {
	case found > 0:
		return false, false
	case q.SearchForTitleIfEmpty:
		return true, false
	case q.SearchForAlternateTitleIfEmpty && q.BackupSearchForAlternateTitle:
		return false, true
	}

	return false, false
}

// performTitleSearch runs the title, absolute-episode, and alternate-title
// queries against one indexer, collecting results into the goroutine-local
// results slice. With CheckUntilFirstFound, it stops querying this indexer
// as soon as any query returned candidate results - the remaining fallback
// queries would only produce redundant candidates.
func (s *ConfigSearcher) performTitleSearch(
	ctx context.Context,
	p *searchParams,
	indcfg *config.IndexersConfig,
	cats int,
	results *apiexternal_v2.NzbSlice,
	altOnly bool,
) error {
	if len(s.searchTitles) > 0 {
		return s.searchChosenTitles(ctx, p, indcfg, cats, results)
	}

	var err error

	// Primary title search
	primarySearched := !altOnly && (p.titlesearch || s.Quality.BackupSearchForTitle)
	if primarySearched {
		// Use SearchFor if populated (includes artist/author for music/books/audiobooks),
		// otherwise fall back to WantedTitle
		searchQuery := p.e.WantedTitle
		if p.e.SearchFor != "" {
			searchQuery = p.e.SearchFor
		}

		if err = s.executeQuerySearch(
			ctx,
			p,
			indcfg,
			cats,
			searchQuery,
			"Title",
			results,
		); err == nil {
			if s.Quality.CheckUntilFirstFound && len(results.Arr) > 0 {
				return nil
			}
		}
	}

	// Absolute episode search (for shows with absolute numbering like anime or long-running series)
	// Only search by absolute episode if it's filled and different from regular episode
	if !altOnly && mediatype.SupportsAbsoluteEpisode(s.Cfgp.IsType) &&
		p.e.Info.AbsoluteEpisode > 0 {
		// Build search string with absolute episode number (e.g., "Series Name E643")
		absoluteSearch := logger.JoinStrings(
			p.e.WantedTitle,
			" E",
			strconv.Itoa(p.e.Info.AbsoluteEpisode),
		)
		// A failed title search must not be masked by a later successful query.
		if errsub := s.executeQuerySearch(
			ctx,
			p,
			indcfg,
			cats,
			absoluteSearch,
			"Absolute Episode",
			results,
		); errsub == nil {
			if s.Quality.CheckUntilFirstFound && len(results.Arr) > 0 {
				return err
			}
		} else if err == nil {
			err = errsub
		}
	}

	// Alternative title search
	if s.Quality.BackupSearchForAlternateTitle && len(p.sourcealttitles) > 0 {
		// Word sets of the titles already searched, to skip redundant
		// searches. The primary title counts only when it was searched.
		searchedWordSets := make([][]string, 0, len(p.sourcealttitles)+1)
		if primarySearched {
			searchedWordSets = append(searchedWordSets, titleToWordSet(p.e.WantedTitle))
		}

		// Cache wanted title for comparison
		wantedTitle := p.e.WantedTitle

		for sourcealttitleIndex := range p.sourcealttitles {
			altTitle := &p.sourcealttitles[sourcealttitleIndex]
			if altTitle.Str1 == "" || altTitle.Str1 == wantedTitle {
				continue
			}

			searchstr := altTitle.Str1
			logger.StringRemoveAllRunesP(&searchstr, '&', '(', ')')

			// Check if this title's words are a subset/superset of an already-searched title
			altWords := titleToWordSet(searchstr)
			if isWordSetRedundant(altWords, searchedWordSets) {
				logger.Logtype("debug", 4).
					Str(logger.StrIndexer, indcfg.Name).
					Str("skipped_title", searchstr).
					Str("primary_title", wantedTitle).
					Msg("Skipping redundant alternate title search")

				continue
			}

			searchedWordSets = append(searchedWordSets, altWords)

			if errsub := s.executeQuerySearch(
				ctx,
				p,
				indcfg,
				cats,
				searchstr,
				"Alternative Title",
				results,
			); errsub == nil {
				if s.Quality.CheckUntilFirstFound && len(results.Arr) > 0 {
					break
				}
			} else if err == nil {
				err = errsub
			}
		}
	}

	return err
}

// searchChosenTitles queries the titles chosen for a manual search, each
// with the year or episode identifier, until the first finds something
// with check_until_first_found.
func (s *ConfigSearcher) searchChosenTitles(
	ctx context.Context,
	p *searchParams,
	indcfg *config.IndexersConfig,
	cats int,
	results *apiexternal_v2.NzbSlice,
) error {
	var err error

	for i := range s.searchTitles {
		searchstr := s.searchTitles[i]
		logger.StringRemoveAllRunesP(&searchstr, '&', '(', ')')

		if errsub := s.executeQuerySearch(
			ctx,
			p,
			indcfg,
			cats,
			searchstr,
			"Chosen Title",
			results,
		); errsub == nil {
			if s.Quality.CheckUntilFirstFound && len(results.Arr) > 0 {
				break
			}
		} else if err == nil {
			err = errsub
		}
	}

	return err
}

// Download iterates through the Accepted list and starts downloading each entry,
// tracking entries already downloaded to avoid duplicates. It handles both movies
// and TV series based on config and entry details.
//
// Optimized: Removed redundant 'downloaded' slice since downloadedMap already
// provides O(1) duplicate tracking. This eliminates unnecessary slice allocations
// and append operations.
func (s *ConfigSearcher) Download() {
	if len(s.Accepted) == 0 {
		return
	}

	preferProtocolFirst(
		s.Accepted,
		func(e *apiexternal_v2.Nzbwithprio) *config.QualityConfig { return s.getentryquality(&e.Info) },
	)

	for acceptedIndex := range s.Accepted {
		if s.checkdownloaded(acceptedIndex) {
			continue
		}

		entry := &s.Accepted[acceptedIndex]

		if acceptedMediaID(s.Cfgp.IsType, entry) == 0 {
			logger.Logtype("warn", 0).
				Uint(logger.StrSeries, s.Cfgp.IsType).
				Str(logger.StrTitle, entry.NZB.Title).
				Str("search_type", s.searchActionType).
				Int(logger.StrPriority, entry.Info.Priority).
				Msg("NZB accepted but has no media ID - skipping download")

			continue
		}

		qualcfg := s.getentryquality(&entry.Info)

		// wait_for_cutoff_hours: the best release is below the cutoff and
		// the first one appeared too recently - wait for a better one.
		if until, wait := s.waitForCutoff(entry, qualcfg); wait {
			logger.Logtype("info", 0).
				Str(logger.StrTitle, entry.NZB.Title).
				Int(logger.StrPriority, entry.Info.Priority).
				Time("until", until).
				Msg("Download held back: waiting for a release reaching the cutoff (wait_for_cutoff_hours)")

			s.downloadedMap[acceptedMediaID(s.Cfgp.IsType, entry)] = struct{}{}

			continue
		}

		// prefer_protocol_wait_hours: a release of the other protocol waits
		// for one of the preferred protocol.
		if until, wait := s.waitForProtocol(entry, qualcfg); wait {
			logger.Logtype("info", 0).
				Str(logger.StrTitle, entry.NZB.Title).
				Str("preferred", qualcfg.PreferProtocol).
				Time("until", until).
				Msg("Download held back: waiting for a release of the preferred protocol (prefer_protocol_wait_hours)")

			s.downloadedMap[acceptedMediaID(s.Cfgp.IsType, entry)] = struct{}{}

			continue
		}

		// check_nzb_contents: a release without a size gets the NZB's, a
		// release with blocked files is passed over for the next one.
		if reason := s.checkNzbContents(entry, qualcfg); reason != "" {
			entry.Reason = reason
			s.logdenied("", entry)

			continue
		}

		if qualcfg == nil {
			logger.Logtype("info", 5).
				Uint(logger.StrSeries, s.Cfgp.IsType).
				Str(logger.StrTitle, entry.NZB.Title).
				Str("search_type", s.searchActionType).
				Int(logger.StrMinPrio, entry.MinimumPriority).
				Int(logger.StrPriority, entry.Info.Priority).
				Msg("NZB found - starting download")
		} else {
			logger.Logtype("info", 6).
				Uint(logger.StrSeries, s.Cfgp.IsType).
				Str(logger.StrTitle, entry.NZB.Title).
				Str(logger.StrQuality, qualcfg.Name).
				Str("search_type", s.searchActionType).
				Int(logger.StrMinPrio, entry.MinimumPriority).
				Int(logger.StrPriority, entry.Info.Priority).
				Msg("NZB found - starting download")
		}

		// Download based on media type using appropriate handler
		var err error

		switch s.Cfgp.IsType {
		case config.MediaTypeMovie:
			err = downloader.DownloadMovie(s.Cfgp, entry)
		case config.MediaTypeSeries:
			err = downloader.DownloadSeriesEpisode(s.Cfgp, entry)
		case config.MediaTypeBook:
			err = downloader.DownloadBook(s.Cfgp, entry)
		case config.MediaTypeComic:
			err = downloader.DownloadComic(s.Cfgp, entry)
		case config.MediaTypeAudiobook:
			err = downloader.DownloadAudiobook(s.Cfgp, entry)
		case config.MediaTypeMusic:
			err = downloader.DownloadAlbum(s.Cfgp, entry)
		}

		if err != nil {
			// Not marked as downloaded, so the next-best release for the same
			// media is tried in this run.
			logger.Logtype("error", 0).
				Err(err).
				Str(logger.StrTitle, entry.NZB.Title).
				Str("search_type", s.searchActionType).
				Msg("Download failed")

			continue
		}

		s.downloadedMap[acceptedMediaID(s.Cfgp.IsType, entry)] = struct{}{}
	}
}

// homeReleaseWait reports whether the missing search of a dbmovies row
// waits for its home release, and from when it searches: the earliest
// digital or physical release less home_release_days_before, else the
// theatrical release plus theatrical_to_home_days (without dates: no wait).
func homeReleaseWait(dbmovieID *uint, q *config.QualityConfig, now time.Time) (time.Time, bool) {
	var digital, physical, theatrical string

	database.GetdatarowArgs(
		"select coalesce(digital_release, ''), coalesce(physical_release, ''), coalesce(substr(release_date, 1, 10), '') from dbmovies where id = ?",
		dbmovieID,
		&digital,
		&physical,
		&theatrical,
	)

	return homeReleaseFrom(digital, physical, theatrical, q, now)
}

// homeReleaseFrom is homeReleaseWait on the dates.
func homeReleaseFrom(
	digital, physical, theatrical string,
	q *config.QualityConfig,
	now time.Time,
) (time.Time, bool) {
	home := ""
	items := []string{digital, physical}

	for itemIndex := range items {
		d := items[itemIndex]
		if len(d) == 10 && (home == "" || d < home) {
			home = d
		}
	}

	var from time.Time

	switch {
	case home != "":
		t, err := time.Parse("2006-01-02", home)
		if err != nil {
			return time.Time{}, false
		}

		from = t.AddDate(0, 0, -int(q.HomeReleaseDaysBefore))

	case q.TheatricalToHomeDays > 0 && len(theatrical) == 10:
		t, err := time.Parse("2006-01-02", theatrical)
		if err != nil {
			return time.Time{}, false
		}

		from = t.AddDate(0, 0, int(q.TheatricalToHomeDays))

	default:
		return time.Time{}, false
	}

	return from, now.Before(from)
}

// defaultBlockedReleaseFiles mark fake or harmful releases when
// blocked_release_files is empty.
var defaultBlockedReleaseFiles = []string{
	".exe",
	".lnk",
	".scr",
	".bat",
	".cmd",
	".vbs",
	".js",
	".msi",
	".com",
	".pif",
}

// rejectedNZBs are the releases check_nzb_contents rejected (by download
// URL, with the reason), so later searches don't fetch them again.
var rejectedNZBs sync.Map

// checkNzbContents reads the NZB of a Usenet release before it is sent
// (check_nzb_contents): the reason to pass it over, "" to send it. A
// release without a size takes the NZB's, which must fit the path's size
// limits. An NZB that can't be read doesn't stop the download.
func (s *ConfigSearcher) checkNzbContents(
	entry *apiexternal_v2.Nzbwithprio,
	qualcfg *config.QualityConfig,
) string {
	if qualcfg == nil || !qualcfg.CheckNzbContents || entry.NZB.IsTorrent ||
		entry.NZB.DownloadURL == "" ||
		entry.NZB.Indexer == nil {
		return ""
	}

	if r, ok := rejectedNZBs.Load(entry.NZB.DownloadURL); ok {
		if reason, ok := r.(string); ok {
			return reason
		}
	}

	contents, err := providers.EnsureIndexer(entry.NZB.Indexer).
		FetchNZB(context.Background(), logger.Checkhtmlentities(entry.NZB.DownloadURL))
	if err != nil {
		logger.Logtype("warn", 0).Err(err).Str(logger.StrTitle, entry.NZB.Title).
			Msg("NZB contents not checked: the NZB couldn't be read")

		return ""
	}

	reason := nzbContentsReason(contents, qualcfg.BlockedReleaseFiles)

	if reason == "" && entry.NZB.Size == 0 && contents.Size > 0 {
		entry.NZB.Size = contents.Size
		if s.filterSizeNzbs(entry) {
			reason = "size from the NZB outside the path's limits"
		}
	}

	if reason != "" {
		rejectedNZBs.Store(entry.NZB.DownloadURL, reason)
	}

	return reason
}

// nzbContentsReason is why an NZB's files make a release unwanted ("" none).
func nzbContentsReason(contents newznab.NZBContents, blocked []string) string {
	if len(blocked) == 0 {
		blocked = defaultBlockedReleaseFiles
	}

	items := contents.Files
	for itemIndex := range items {
		f := items[itemIndex]
		ext := strings.ToLower(filepath.Ext(f))

		if ext != "" && logger.SlicesContainsI(blocked, ext) {
			return logger.JoinStrings(
				"the NZB contains ",
				filepath.Base(f),
				" (blocked_release_files)",
			)
		}
	}

	return ""
}

// waitForCutoff reports whether the download of entry (the best accepted
// release of its media) waits for one reaching the quality's cutoff, and
// until when: wait_for_cutoff_hours after the oldest accepted release of
// the same media appeared. Releases without a publish date don't wait.
func (s *ConfigSearcher) waitForCutoff(
	entry *apiexternal_v2.Nzbwithprio,
	qualcfg *config.QualityConfig,
) (time.Time, bool) {
	if qualcfg == nil || qualcfg.WaitForCutoffHours == 0 ||
		parser.ComparablePriority(&entry.Info, s.Cfgp) >= qualcfg.CutoffPriority {
		return time.Time{}, false
	}

	mid := acceptedMediaID(s.Cfgp.IsType, entry)

	var first time.Time

	for acceptedIndex := range s.Accepted {
		pub := s.Accepted[acceptedIndex].NZB.PubDate
		if pub.IsZero() || acceptedMediaID(s.Cfgp.IsType, &s.Accepted[acceptedIndex]) != mid {
			continue
		}

		if first.IsZero() || pub.Before(first) {
			first = pub
		}
	}

	if first.IsZero() {
		return time.Time{}, false
	}

	until := first.Add(time.Duration(qualcfg.WaitForCutoffHours) * time.Hour)

	return until, time.Now().Before(until)
}

// releaseProtocol is a release's protocol: usenet or torrent.
func releaseProtocol(entry *apiexternal_v2.Nzbwithprio) string {
	if entry.NZB.IsTorrent {
		return "torrent"
	}

	return "usenet"
}

// preferProtocolFirst moves the releases of their quality's prefer_protocol
// before the others (each part keeps its order): Download takes the first
// release per media, so the preferred protocol is tried first.
func preferProtocolFirst(
	accepted []apiexternal_v2.Nzbwithprio,
	qualityOf func(*apiexternal_v2.Nzbwithprio) *config.QualityConfig,
) {
	preferred := make([]bool, len(accepted))
	found := false

	for acceptedIndex := range accepted {
		q := qualityOf(&accepted[acceptedIndex])
		if q != nil && q.PreferProtocol != "" &&
			strings.EqualFold(q.PreferProtocol, releaseProtocol(&accepted[acceptedIndex])) {
			preferred[acceptedIndex], found = true, true
		}
	}

	if !found {
		return
	}

	ordered := make([]apiexternal_v2.Nzbwithprio, 0, len(accepted))

	firstList := []bool{true, false}
	for firstIndex := range firstList {
		for acceptedIndex2 := range accepted {
			if preferred[acceptedIndex2] == firstList[firstIndex] {
				ordered = append(ordered, accepted[acceptedIndex2])
			}
		}
	}

	copy(accepted, ordered)
}

// waitForProtocol reports whether a release of the protocol its quality
// doesn't prefer waits, and until when: prefer_protocol_wait_hours after
// the oldest such release of the same media appeared.
func (s *ConfigSearcher) waitForProtocol(
	entry *apiexternal_v2.Nzbwithprio,
	qualcfg *config.QualityConfig,
) (time.Time, bool) {
	if qualcfg == nil || qualcfg.PreferProtocol == "" || qualcfg.PreferProtocolWaitHours == 0 ||
		strings.EqualFold(qualcfg.PreferProtocol, releaseProtocol(entry)) {
		return time.Time{}, false
	}

	mid := acceptedMediaID(s.Cfgp.IsType, entry)

	var first time.Time

	for acceptedIndex := range s.Accepted {
		pub := s.Accepted[acceptedIndex].NZB.PubDate
		if pub.IsZero() || acceptedMediaID(s.Cfgp.IsType, &s.Accepted[acceptedIndex]) != mid ||
			releaseProtocol(&s.Accepted[acceptedIndex]) != releaseProtocol(entry) {
			continue
		}

		if first.IsZero() || pub.Before(first) {
			first = pub
		}
	}

	if first.IsZero() {
		return time.Time{}, false
	}

	until := first.Add(time.Duration(qualcfg.PreferProtocolWaitHours) * time.Hour)

	return until, time.Now().Before(until)
}

// acceptedMediaID returns the media ID Download keys on for the given media type.
func acceptedMediaID(isType uint, entry *apiexternal_v2.Nzbwithprio) uint {
	switch isType {
	case config.MediaTypeMovie:
		return entry.NzbmovieID
	case config.MediaTypeSeries:
		return entry.NzbepisodeID
	case config.MediaTypeBook:
		return entry.NzbbookID
	case config.MediaTypeComic:
		return entry.NzbcomicID
	case config.MediaTypeAudiobook:
		return entry.NzbaudiobookID
	case config.MediaTypeMusic:
		return entry.NzbalbumID
	}

	return 0
}

// Close closes the ConfigSearcher, including closing any open connections and clearing resources.
func (s *ConfigSearcher) Close() {
	if s == nil {
		return
	}

	plsearcher.Put(s)
}

// searchparse parses the raw search results, runs validation on each entry, assigns quality
// profiles and priorities, separates accepted and denied entries, and sorts accepted entries
// by priority.
//
// Optimized: Hoisted handler lookup outside the loop, removed redundant slice assignment,
// and cached frequently accessed values.
func (s *ConfigSearcher) searchparse(
	e *apiexternal_v2.Nzbwithprio,
	alttitles []syncops.DbstaticTwoStringOneInt,
) {
	rawLen := len(s.Raw.Arr)
	if rawLen == 0 {
		return
	}

	// Reset slices while preserving capacity
	s.Denied = s.Denied[:0]
	s.Accepted = s.Accepted[:0]

	// Hoist handler lookup outside the loop - single lookup instead of per-entry
	handler := mediatype.Get(s.Cfgp.IsType)

	// Cache search type comparison result
	// Artist/author searches should also use RSS processing path (getmediadatarss)
	isRSS := s.searchActionType == logger.StrRss || s.isArtistAuthorSearch || s.isSeasonSearch

	for rawidx := range s.Raw.Arr {
		entry := &s.Raw.Arr[rawidx]
		if !s.validateBasicEntry(entry) {
			continue
		}

		if s.checkprocessed(&entry.NZB) {
			continue
		}

		if s.validateSize(entry) {
			continue
		}

		if s.checksingletrack(entry) {
			continue
		}

		if !isRSS && s.checkcorrectid(e, entry) {
			continue
		}

		parser_v2.ParseFileP(
			entry.NZB.Title,
			false,
			false,
			s.Cfgp,
			-1,
			&entry.Info,
		)

		// For music, fall back to category-inferred format when the release title
		// has no explicit format indicator (e.g. "DENNISONN-Polyhedron EP-(XR593)-WEB-2026-PTC"
		// has category 3010=MP3 but no "MP3" or "FLAC" in the name).
		if s.Cfgp.IsType == config.MediaTypeMusic && entry.Info.AudioFormat == "" {
			entry.Info.AudioFormat = audioFormatFromCategory(entry.NZB.Category)
		}

		// For movies/series, fall back to category-inferred resolution when the release title
		// has no explicit resolution indicator.
		if (s.Cfgp.IsType == config.MediaTypeMovie || s.Cfgp.IsType == config.MediaTypeSeries) &&
			entry.Info.Resolution == "" && entry.NZB.Category != "" && entry.NZB.Indexer != nil {
			if provider := providers.EnsureIndexer(entry.NZB.Indexer); provider != nil {
				entry.Info.Resolution = resolutionFromCategory(
					entry.NZB.Category,
					provider.SupportedCategories(),
				)
			}
		}

		if handler != nil {
			handler.ClearUntrustedID(entry)
		}

		if err := parser.GetDBIDs(&entry.Info, s.Cfgp, true, false); err != nil &&
			!s.searchedMovieTitle(e, entry, isRSS, err) {
			s.logdenied1Str(
				err.Error(),
				entry,
				strCheckedFor,
				entry.Info.Title,
			)

			continue
		}

		var qual *config.QualityConfig

		if isRSS {
			skip, q := s.getmediadatarss(entry, -1, false)
			if skip {
				continue
			}

			qual = q
		} else {
			if s.getmediadata(e, entry) {
				continue
			}

			qual = s.Quality
			entry.WantedAlternates = alttitles
		}

		// needs the identifier from getmediadata

		if qual == nil {
			qual = s.getentryquality(&entry.Info)
			if qual == nil {
				s.logdenied("unknown Quality", entry)

				continue
			}
		}

		if s.validateEntry(e, entry, qual) {
			continue
		}

		s.Accepted = append(s.Accepted, *entry)
		// Track in optimization maps for O(1) duplicate detection
		if entry.NZB.DownloadURL != "" {
			s.processedURLs[entry.NZB.DownloadURL] = struct{}{}
		}

		if entry.NZB.Title != "" {
			s.processedTitles[entry.NZB.Title] = struct{}{}
			s.processedNorm[normalizedTitleKey(entry.NZB.Title, entry.NZB.Size)] = struct{}{}
		}

		// Only a search for one item stops at the first match: RSS, season
		// and artist/author results hold releases of many items, and their
		// feed position is saved already, so the rest would never be seen.
		if qual.CheckUntilFirstFound && !isRSS {
			break
		}
	}

	if database.DBLogLevel == logger.StrDebug {
		logger.Logtype("debug", 1).
			Int("Count", rawLen).
			Msg("Entries found")
	}

	if len(s.Denied) > 0 {
		s.logDenialSummary()
	}

	if len(s.Accepted) > 1 {
		sortAcceptedByPriority(s.Accepted)
	}
}

// sortAcceptedByPriority orders accepted releases best-first, keeping indexer
// order for equal ones, because Download takes the first entry per media and
// skips the rest. Releases that name their episode by number come before ones
// matched by episode title (surer), then by highest priority.
func sortAcceptedByPriority(accepted []apiexternal_v2.Nzbwithprio) {
	slices.SortStableFunc(accepted, func(a, b apiexternal_v2.Nzbwithprio) int {
		if a.Info.TitleMatched != b.Info.TitleMatched {
			if a.Info.TitleMatched {
				return 1
			}

			return -1
		}

		return cmp.Compare(b.Info.Priority, a.Info.Priority)
	})
}

// executeQuerySearch performs a Newznab query search for media content
// using the provided search parameters, indexer configuration, and quality settings,
// collecting results into the given results slice.
//
// Parameters:
//   - p: Search parameters containing media entry details
//   - indcfg: Indexers configuration
//   - cats: Category identifier for the search
//   - searchTerm: Term used for searching media content
//   - searchType: Type of search being performed
//   - results: Destination slice for found entries (goroutine-local during indexer searches)
func (s *ConfigSearcher) executeQuerySearch(
	ctx context.Context,
	p *searchParams,
	indcfg *config.IndexersConfig,
	cats int,
	searchTerm, searchType string,
	results *apiexternal_v2.NzbSlice,
) error {
	_, _, err := providers.EnsureIndexer(indcfg).QueryTitle(
		ctx, s.Cfgp, &p.e, indcfg, s.Quality, searchTerm, cats, results,
	)

	if err != nil && !errors.Is(err, logger.ErrToWait) && !errors.Is(err, newznab.ErrBroke) {
		// p is shared across all concurrent per-indexer goroutines (see
		// searchindexers) - write the id straight into the log call instead
		// of through p.e.Info.TempID, which was an unsynchronized write to
		// that shared struct.
		logsearcherror(
			logger.JoinStrings("Error Searching Media by ", searchType),
			p.mediaid,
			s.Cfgp.IsType,
			searchTerm,
			err,
		)

		return err
	}

	return nil
}

// searchedMovieTitle takes a release that a search for one movie found but
// whose title names no movie of the library, when its title is that of the
// searched movie (articles aside, with its year): "Christmas at the Keller
// Ranch" for "Christmas at Keller Ranch".
func (s *ConfigSearcher) searchedMovieTitle(
	e, entry *apiexternal_v2.Nzbwithprio,
	isRSS bool,
	err error,
) bool {
	if isRSS || e == nil || e.Dbid == 0 || e.NzbmovieID == 0 || e.WantedTitle == "" ||
		s.Cfgp.IsType != config.MediaTypeMovie || !errors.Is(err, logger.ErrNotFoundDbmovie) ||
		e.Info.Year == 0 || s.Quality == nil {
		return false
	}

	if !database.ChecknzbtitleB(
		e.WantedTitle,
		"",
		entry.NZB.Title,
		s.Quality.CheckYear1,
		e.Info.Year,
	) {
		return false
	}

	entry.Info.DbmovieID = e.Dbid
	entry.Info.MovieID = e.NzbmovieID
	entry.Info.ListID = e.Info.ListID

	return true
}

// getmediadata validates the media data in the given entry against the
// source entry to determine if it is a match. It sets various priority
// and search control fields on the entry based on the source entry
// configuration. Returns true to skip/reject the entry if no match, false
// to continue processing if a match.
func (s *ConfigSearcher) getmediadata(sourceentry, entry *apiexternal_v2.Nzbwithprio) bool {
	if sourceentry == nil {
		s.logdenied("no sourceentry", entry)

		return true
	}

	handler := mediatype.Get(s.Cfgp.IsType)
	if handler == nil {
		return true
	}

	if !handler.CheckMediaMatch(sourceentry, entry) {
		reason := handler.GetUnwantedReason()
		logger.Logtype("debug", 0).
			Str(logger.StrReason, reason).
			Str(logger.StrTitle, entry.NZB.Title).
			Uint(logger.StrFound, handler.GetFoundID(entry)).
			Uint(logger.StrWanted, handler.GetNzbID(sourceentry)).
			Str(logger.StrConfig, s.Cfgp.NamePrefix).
			Msg(skippedstr)

		entry.Reason = reason
		s.logdenied("", entry)

		return true
	}

	handler.SetNzbID(entry, handler.GetNzbID(sourceentry))

	entry.Dbid = sourceentry.Dbid
	entry.MinimumPriority = sourceentry.MinimumPriority
	entry.DontSearch = sourceentry.DontSearch
	entry.DontUpgrade = sourceentry.DontUpgrade
	entry.WantedTitle = sourceentry.WantedTitle

	return false
}

// getmediadatarss processes an Nzbwithprio entry for adding to the RSS feed.
// It handles movie and series entries using the registered media type handler.
// For movies, it tries to add the entry to the list with ID addinlistid, or adds it if addifnotfound is true.
// For series, it validates the series/episode identifiers.
// It returns true if the entry should be skipped.
func (s *ConfigSearcher) getmediadatarss(
	entry *apiexternal_v2.Nzbwithprio,
	addinlistid int,
	addifnotfound bool,
) (bool, *config.QualityConfig) {
	handler := mediatype.Get(s.Cfgp.IsType)
	if handler == nil {
		return true, nil
	}

	// Handle list ID setting (for movies: sets ListID from addinlistid)
	handler.HandleRSSListID(entry, addinlistid)

	// Movie-specific: check for addifnotfound with IMDB and handle movie import
	if s.Cfgp.IsType == config.MediaTypeMovie {
		if entry.Info.DbmovieID == 0 &&
			(!addifnotfound || !logger.HasPrefixI(entry.NZB.IMDBID, logger.StrTt)) {
			s.logdenied("unwanted DBMovie", entry)

			return true, nil
		}

		// Movie-specific: handle movie import if needed
		if addifnotfound && (entry.Info.DbmovieID == 0 || entry.Info.MovieID == 0) &&
			logger.HasPrefixI(entry.NZB.IMDBID, logger.StrTt) {
			if skip := s.handleMovieImport(entry, addinlistid); skip {
				return true, nil
			}
		}
	}

	if reason := handler.ValidateRSSIDs(entry); reason != "" {
		s.logdenied(reason, entry)

		return true, nil
	}

	handler.SetRSSIDs(entry)

	getrssdata(s.Cfgp.IsType, entry)

	entry.Info.ListID = s.Cfgp.GetMediaListsEntryListID(entry.Listname)

	if entry.Quality == "" {
		return false, config.GetSettingsQuality(s.Cfgp.DefaultQuality)
	}

	return false, config.GetSettingsQuality(entry.Quality)
}

// performIDSearch searches for media content using either IMDB (for movies) or TVDB (for TV series) identifiers
// on the given indexer, collecting results into the goroutine-local results slice.
func (s *ConfigSearcher) performIDSearch(
	ctx context.Context,
	p *searchParams,
	indcfg *config.IndexersConfig,
	cats int,
	results *apiexternal_v2.NzbSlice,
) error {
	// Query-only media types (books, audiobooks, music) don't support ID-based search
	// as they don't have IMDB/TVDB IDs. Return nil to fall through to title search.
	if !mediatype.SupportsIDSearch(s.Cfgp.IsType) {
		return nil
	}

	var err error

	if h := mediatype.Get(s.Cfgp.IsType); h != nil {
		err = h.PerformIDSearch(ctx, indcfg, s.Quality, &p.e, cats, results)
	}

	if err != nil && !errors.Is(err, logger.ErrToWait) {
		// See executeQuerySearch: p is shared across concurrent per-indexer
		// goroutines, so avoid writing through p.e.Info.TempID here too.
		logsearcherror("Error Searching Media by ID", p.mediaid, s.Cfgp.IsType, "", err)

		return err
	}

	return nil
}

// handleMovieImport attempts to import a movie into the system when necessary.
// It checks if movie import is allowed, performs database lookups, and handles
// movie entry creation for a given NZB entry. Returns true if import should be
// skipped, false if successful.
//
// Parameters:
//   - entry: The NZB entry containing movie information
//   - addinlistid: The list ID to add the movie to
//
// Returns a boolean indicating whether movie import processing should be halted.
func (s *ConfigSearcher) handleMovieImport(
	entry *apiexternal_v2.Nzbwithprio,
	addinlistid int,
) bool {
	if addinlistid == -1 {
		return true
	}

	if entry.Info.DbmovieID == 0 {
		bl, err := importfeed.AllowMovieImport(&entry.NZB.IMDBID, s.Cfgp.Lists[addinlistid].CfgList)
		if err != nil {
			s.logdenied(err.Error(), entry)

			return true
		}

		if !bl {
			s.logdenied("unallowed DBMovie", entry)

			return true
		}

		entry.Info.DbmovieID, err = importfeed.JobImportMovies(
			entry.NZB.IMDBID,
			s.Cfgp,
			addinlistid,
			true,
			false,
		)
		if err != nil {
			s.logdenied(err.Error(), entry)

			return true
		}
	}

	if entry.Info.MovieID == 0 {
		if entry.Info.DbmovieID != 0 {
			database.Scanrowsdyn(
				false, database.QueryMoviesGetIDByDBIDListname,
				&entry.Info.MovieID, &entry.Info.DbmovieID, &s.Cfgp.Lists[addinlistid].Name,
			)
		}

		if entry.Info.MovieID == 0 {
			err := importfeed.Checkaddmovieentry(
				&entry.Info.DbmovieID,
				s.Cfgp,
				&s.Cfgp.Lists[addinlistid],
				entry.NZB.IMDBID,
			)
			if err != nil {
				s.logdenied(err.Error(), entry)

				return true
			}

			if entry.Info.DbmovieID != 0 {
				database.Scanrowsdyn(
					false, database.QueryMoviesGetIDByDBIDListname,
					&entry.Info.MovieID, &entry.Info.DbmovieID, &s.Cfgp.Lists[addinlistid].Name,
				)
			}
		}
	}

	return false
}

// getrssdata retrieves RSS data for the given movie ID, and populates the
// provided Nzbwithprio entry with the retrieved data, including the
// DontSearch, DontUpgrade, Listname, Quality, and WantedTitle fields.
// If isType is true, the function will use a different set of query
// parameters to retrieve the data.
func getrssdata(isType uint, entry *apiexternal_v2.Nzbwithprio) {
	handler := mediatype.Get(isType)
	mediaID := handler.GetRSSMediaID(entry)
	database.GetdatarowArgs(
		mtstrings.GetStringsMap(isType, "GetRSSData"),
		&mediaID,
		&entry.DontSearch,
		&entry.DontUpgrade,
		&entry.Listname,
		&entry.Quality,
		&entry.WantedTitle,
	)
}

// isIndexerBlocked checks if an indexer is temporarily blocked due to previous failures.
// It returns true if the indexer has failed within the configured block interval,
// preventing repeated attempts to use a problematic indexer.
// Returns false if blocking is disabled or no recent failures are found.
func (*ConfigSearcher) isIndexerBlocked(url *string) bool {
	if config.GetSettingsGeneral().FailedIndexerBlockTime == 0 {
		return false
	}

	blockinterval := -1 * config.GetSettingsGeneral().FailedIndexerBlockTime
	intval := logger.TimeGetNow().Add(time.Minute * time.Duration(blockinterval))

	return database.Getdatarow[uint](
		false,
		"select count() from indexer_fails where last_fail > ? and indexer = ?",
		&intval, url,
	) >= 1
}

// recordIndexerFail notes a failed indexer query in indexer_fails (what
// isIndexerBlocked reads), not for no results, a rate limit or a cancel.
func recordIndexerFail(ctx context.Context, url *string, err error) {
	if err == nil || *url == "" || ctx.Err() != nil || errors.Is(err, logger.Errnoresults) ||
		errors.Is(
			err,
			logger.ErrToWait,
		) || errors.Is(err, logger.ErrDisabled) || isRateLimitError(err) ||
		errors.Is(err, context.Canceled) || errors.Is(err, newznab.ErrUnsupportedQuery) {
		return
	}

	database.RecordIndexerFail(url)
}

// findIndexerConfig searches for an indexer configuration in the Quality.Indexer slice
// based on the provided templateList. It performs a case-insensitive comparison
// of the TemplateIndexer field. Uses an O(1) cache to avoid repeated O(n) searches.
// Returns the index of the matching indexer or -1 if no match is found.
func (s *ConfigSearcher) findIndexerConfig(templateList string) int {
	// Check cache first - O(1)
	if idx, exists := s.indexerConfigMap[templateList]; exists {
		return idx
	}

	// Cache miss - do O(n) search and populate cache
	for indexerIndex := range s.Quality.Indexer {
		if s.Quality.Indexer[indexerIndex].TemplateIndexer == templateList ||
			strings.EqualFold(s.Quality.Indexer[indexerIndex].TemplateIndexer, templateList) {
			s.indexerConfigMap[templateList] = indexerIndex
			return indexerIndex
		}
	}

	// Cache negative result to avoid repeated failed lookups
	s.indexerConfigMap[templateList] = -1

	return -1
}

// setQualityConfig sets the quality configuration for the ConfigSearcher.
// If the current quality is nil or different from the provided quality name,
// it updates the quality based on the given name or falls back to the default quality.
// If the quality name is empty or not found in the settings, it uses the default quality.
func (s *ConfigSearcher) setQualityConfig(qualityName *string) {
	if s.Quality != nil && s.Quality.Name == *qualityName {
		return
	}

	if *qualityName == "" {
		s.Quality = config.GetSettingsQuality(s.Cfgp.DefaultQuality)
	} else {
		var ok bool

		s.Quality, ok = config.GetSettingsQualityOk(*qualityName)
		if !ok {
			s.Quality = config.GetSettingsQuality(s.Cfgp.DefaultQuality)
		}
	}
}

// getsearchtype returns the search type string based on the minimumPriority,
// dont, and force parameters. If minimumPriority is 0, returns "missing".
// If dont is true and force is false, returns a disabled error.
// Otherwise returns "upgrade".
func getsearchtype(minimumPriority int, dont, force bool) (string, error) {
	switch {
	case minimumPriority == 0:
		return "missing", nil
	case dont && !force:
		return "", logger.ErrDisabled
	default:
		return "upgrade", nil
	}
}

// searchlog logs information about the results of a media search, including the number of accepted and denied entries.
// The function takes the following parameters:
// - typev: a string indicating the type of log message (e.g. "info", "error")
// - msg: a string describing the search event
// - p: a pointer to a searchParams struct containing information about the search.
func (s *ConfigSearcher) searchlog(typev, msg string, p *searchParams) {
	// Only create log entry if we have results to report
	if len(s.Accepted) == 0 && len(s.Denied) == 0 && typev != "error" && typev != "warn" {
		return
	}

	logv := logger.Logtype(typev, 1).
		Uint(logger.StrID, p.mediaid).
		Uint(logger.StrSeries, s.Cfgp.IsType).
		Bool(strTitlesearch, p.titlesearch)

	if len(s.Accepted) >= 1 {
		logv.Int(logger.StrAccepted, len(s.Accepted))
	}

	if len(s.Denied) >= 1 {
		logv.Int(logger.StrDenied, len(s.Denied))
	}

	logv.Msg(msg)
}

// logsearcherror logs an error during a search operation with details about the media search context.
// It skips logging for expected errors when in debug mode to reduce noise.
// The function logs the error with media ID, series flag, title, and the specific error message.
func logsearcherror(msg string, id uint, isType uint, title string, err error) {
	// Skip logging for expected errors in debug mode
	if database.DBLogLevel == logger.StrDebug && isExpectedError(err) {
		return
	}

	// Skip logging rate limit errors
	if isRateLimitError(err) {
		return
	}

	logger.Logtype(logger.ErrorLevel(err), 1).
		Uint(strMediaid, id).
		Uint(logger.StrSeries, isType).
		Str(logger.StrTitle, title).
		Err(err).
		Msg(msg)
}

// logDenialSummary logs one aggregated line of denial reasons for the current
// search (e.g. "lower Prio=12, unwanted Title=9"), so "why was nothing
// grabbed" is answerable without trawling per-entry debug lines.
func (s *ConfigSearcher) logDenialSummary() {
	counts := make(map[string]int, 8)

	for deniedIndex := range s.Denied {
		reason := s.Denied[deniedIndex].Reason
		if reason == "" {
			reason = "other"
		}

		counts[reason]++
	}

	var b strings.Builder

	for reason, count := range counts {
		if b.Len() > 0 {
			b.WriteString(", ")
		}

		b.WriteString(reason)
		b.WriteByte('=')
		b.WriteString(strconv.Itoa(count))
	}

	logger.Logtype("debug", 3).
		Int(logger.StrDenied, len(s.Denied)).
		Int(logger.StrAccepted, len(s.Accepted)).
		Str(logger.StrReason, b.String()).
		Msg("Denial summary")
}

// deniedappend appends the given Nzbwithprio entry to the ConfigSearcher's Denied slice
// and marks its download URL processed. Not its title: many denials depend on
// the indexer (no size, the indexer's regex or size limits), and the same
// release from another indexer may pass.
func (s *ConfigSearcher) deniedappend(entry *apiexternal_v2.Nzbwithprio) {
	s.Denied = append(s.Denied, *entry)

	if entry.NZB.DownloadURL != "" {
		s.processedURLs[entry.NZB.DownloadURL] = struct{}{}
	}
}

// logdenied logs a denied entry with the given reason and optional additional fields.
// It sets the reason and additional reason on the entry, and appends the entry to s.Denied.
func (s *ConfigSearcher) logdenied(reason string, entry *apiexternal_v2.Nzbwithprio) {
	if reason != "" {
		entry.Reason = reason
		logger.Logtype("debug", 1).
			Str(logger.StrReason, entry.Reason).
			Str(logger.StrTitle, entry.NZB.Title).
			Msg(skippedstr)
	}

	s.deniedappend(entry)
}

// logdenied1Int64 logs a denied entry with the given reason and the NZB size as an additional int64 field.
// It sets the reason and additional int64 field on the entry, and appends the entry to s.Denied.
func (s *ConfigSearcher) logdenied1Int64(reason string, entry *apiexternal_v2.Nzbwithprio) {
	if reason != "" {
		entry.Reason = reason
		logger.Logtype("debug", 1).
			Str(logger.StrReason, entry.Reason).
			Str(logger.StrTitle, entry.NZB.Title).
			Int64(logger.StrFound, entry.NZB.Size).
			Msg(skippedstr)

		entry.AdditionalReasonInt = entry.NZB.Size
	}

	s.deniedappend(entry)
}

// logdenied1UInt16 logs a denied entry with the given reason and an additional uint16 field.
// It sets the reason and additional uint16 field on the entry, and appends the entry to s.Denied.
func (s *ConfigSearcher) logdenied1UInt16(
	reason string,
	entry *apiexternal_v2.Nzbwithprio,
	value1 uint16,
) {
	if reason != "" {
		entry.Reason = reason
		logger.Logtype("debug", 1).
			Str(logger.StrReason, entry.Reason).
			Str(logger.StrTitle, entry.NZB.Title).
			Uint16(logger.StrWanted, value1).
			Msg(skippedstr)

		entry.AdditionalReasonInt = int64(value1)
	}

	s.deniedappend(entry)
}

// logdenied1Str logs a denied entry with the given reason and an additional string field.
// It sets the reason and additional string field on the entry, and appends the entry to s.Denied.
func (s *ConfigSearcher) logdenied1Str(
	reason string,
	entry *apiexternal_v2.Nzbwithprio,
	field1 string,
	value1 string,
) {
	if reason != "" {
		entry.Reason = reason
		logger.Logtype("debug", 1).
			Str(logger.StrReason, entry.Reason).
			Str(logger.StrTitle, entry.NZB.Title).
			Str(field1, value1).
			Msg(skippedstr)

		entry.AdditionalReasonStr = value1
	}

	s.deniedappend(entry)
}

// logdenied1StrNo logs a denied entry with the given reason and an additional string field.
// It sets the reason and additional string field on the entry, and appends the entry to s.Denied.
func (s *ConfigSearcher) logdenied1StrNo(
	reason string,
	entry *apiexternal_v2.Nzbwithprio,
	value1 *database.ParseInfo,
) {
	if reason != "" {
		entry.Reason = reason
		logger.Logtype("debug", 1).
			Str(logger.StrReason, entry.Reason).
			Str(logger.StrTitle, entry.NZB.Title).
			Str(strIdentifier, value1.Identifier).
			Msg(skippedstr)
	}

	s.deniedappend(entry)
}

// SearchArtistMissing searches for missing albums by artist name.
// It finds up to 20 random artists with missing albums and searches for each.
func SearchArtistMissing(ctx context.Context, cfgp *config.MediaTypeConfig) error {
	return searchArtistsOrAuthors(ctx, cfgp, true, true)
}

// SearchArtistUpgrade searches for albums needing quality upgrade by artist name.
func SearchArtistUpgrade(ctx context.Context, cfgp *config.MediaTypeConfig) error {
	return searchArtistsOrAuthors(ctx, cfgp, false, true)
}

// SearchAuthorAudiobookMissing searches for missing audiobooks by author name.
func SearchAuthorAudiobookMissing(ctx context.Context, cfgp *config.MediaTypeConfig) error {
	return searchArtistsOrAuthors(ctx, cfgp, true, false)
}

// SearchAuthorAudiobookUpgrade searches for audiobooks needing quality upgrade by author name.
func SearchAuthorAudiobookUpgrade(ctx context.Context, cfgp *config.MediaTypeConfig) error {
	return searchArtistsOrAuthors(ctx, cfgp, false, false)
}

// SearchAuthorBookMissing searches for missing books by author name.
func SearchAuthorBookMissing(ctx context.Context, cfgp *config.MediaTypeConfig) error {
	return searchArtistsOrAuthors(ctx, cfgp, true, false)
}

// SearchAuthorBookUpgrade searches for books needing quality upgrade by author name.
func SearchAuthorBookUpgrade(ctx context.Context, cfgp *config.MediaTypeConfig) error {
	return searchArtistsOrAuthors(ctx, cfgp, false, false)
}

// searchArtistsOrAuthors is the core function that searches by artist/author name.
// forMissing: true for missing items, false for upgrades
// isMusic: true for music (artists), false for audiobooks/books (authors).
func searchArtistsOrAuthors(
	ctx context.Context,
	cfgp *config.MediaTypeConfig,
	forMissing bool,
	isMusic bool,
) error {
	if cfgp == nil {
		return logger.ErrCfgpNotFound
	}

	// Build list arguments
	args := logger.PLArrAny.Get()
	defer logger.PLArrAny.Put(args)

	// cfgp.ListsNames is pre-built in setupMediaConfig — reuse it directly.
	// &cfgp.ListsNames[i] points into the stable config backing array (safe to hold across the query).
	listnames := cfgp.ListsNames
	for listnameIndex := range listnames {
		args.Arr = append(args.Arr, &listnames[listnameIndex])
	}

	// Debug: log listnames being searched
	logger.Logtype("debug", 2).
		Strs("listnames", listnames).
		Msg("Artist/author search listnames")

	// Get the handler for this media type
	handler := mediatype.Get(cfgp.IsType)
	if handler == nil {
		return logger.ErrNotFound
	}

	// Build query key based on missing/upgrade
	var queryKey, queryEndKey string

	if isMusic {
		if forMissing {
			queryKey = "SearchArtistsMissing"
			queryEndKey = "SearchArtistsMissingEnd"
		} else {
			queryKey = "SearchArtistsUpgrade"
			queryEndKey = "SearchArtistsUpgradeEnd"
		}
	} else {
		if forMissing {
			queryKey = "SearchAuthorsMissing"
			queryEndKey = "SearchAuthorsMissingEnd"
		} else {
			queryKey = "SearchAuthorsUpgrade"
			queryEndKey = "SearchAuthorsUpgradeEnd"
		}
	}

	// Build the query with list placeholders
	query := logger.JoinStrings(
		mtstrings.GetStringsMap(cfgp.IsType, queryKey),
		cfgp.ListsQu,
		mtstrings.GetStringsMap(cfgp.IsType, queryEndKey),
	)

	// Debug: log query and args
	logger.Logtype("debug", 2).
		Str("query", query).
		Int("num_args", len(args.Arr)).
		Bool("is_music", isMusic).
		Bool("for_missing", forMissing).
		Msg("Artist/author search query")

	// Get artists/authors with missing/upgrade items
	rows := database.GetrowsN[database.DbstaticOneStringOneUInt](
		false,
		20,
		query,
		args.Arr...,
	)

	if len(rows) == 0 {
		logger.Logtype("debug", 2).
			Bool("missing", forMissing).
			Bool("is_music", isMusic).
			Msg("No artists/authors found for search")

		return nil
	}

	searchType := "missing"
	if !forMissing {
		searchType = "upgrade"
	}

	entityType := "author"
	if isMusic {
		entityType = "artist"
	}

	logger.Logtype("info", 2).
		Int("count", len(rows)).
		Str("type", searchType).
		Str("entity", entityType).
		Msg("Starting artist/author search")

	var err error

	for rowIndex := range rows {
		if errctx := logger.CheckContextEnded(ctx); errctx != nil {
			return errctx
		}

		if errsub := searchSingleArtistOrAuthor(
			ctx,
			cfgp,
			&rows[rowIndex],
			forMissing,
		); errsub != nil {
			err = errsub
		}
	}

	return err
}

// vaAlternateName returns the alternate form of a VA/Various Artists name,
// or empty string if the name is not a VA variant.
func vaAlternateName(name string) string {
	name = strings.TrimSpace(name)
	if strings.EqualFold(name, "va") || strings.EqualFold(name, "v.a.") ||
		strings.EqualFold(name, "v.a") {
		return "Various Artists"
	}

	if strings.EqualFold(name, "various artists") {
		return "VA"
	}

	return ""
}

// searchSingleArtistOrAuthor searches for a single artist/author's items.
func searchSingleArtistOrAuthor(
	ctx context.Context,
	cfgp *config.MediaTypeConfig,
	row *database.DbstaticOneStringOneUInt,
	forMissing bool,
) error {
	if row.Str == "" {
		return nil
	}

	// Get first available quality config
	var quality *config.QualityConfig

	lsts := cfgp.Lists
	for lstIndex := range lsts {
		lst := lsts[lstIndex]
		if lst.CfgQuality != nil {
			quality = lst.CfgQuality
			break
		}
	}

	if quality == nil {
		return nil
	}

	searchType := "missing"
	if !forMissing {
		searchType = "upgrade"
	}

	logger.Logtype("info", 3).
		Str("name", row.Str).
		Uint("id", row.Num).
		Str("type", searchType).
		Msg("Searching for artist/author")

	// Create a new searcher
	s := NewSearcher(cfgp, quality, logger.StrRss, nil)
	if s == nil {
		return errSearchvarEmpty
	}

	defer s.Close()

	// Mark this as an artist/author search to ensure getmediadatarss is used
	s.isArtistAuthorSearch = true

	// Set up search params
	p := plsearchparam.Get()
	defer plsearchparam.Put(p)

	p.searchtype = searchTypeMissing
	p.titlesearch = true

	// Set the search query to the artist/author name
	// Note: Don't set WantedTitle here - it will be populated from the database
	// by getrssdata for each matched album/book/audiobook during result processing
	p.e.SearchFor = row.Str

	// Search all indexers with the artist/author name
	s.searchindexers(ctx, false, p)

	// Also search with alternate VA/Various Artists form
	altName := vaAlternateName(row.Str)
	if altName != "" {
		p.e.SearchFor = altName
		s.searchindexers(ctx, false, p)
	}

	// For audiobooks, also search by series name if the author has any
	if cfgp.IsType == config.MediaTypeAudiobook {
		seriesNames := database.Getrowssize[string](
			false,
			"SELECT count(DISTINCT series_name) FROM dbaudiobooks JOIN dbaudiobook_authors ON dbaudiobooks.id = dbaudiobook_authors.dbaudiobook_id WHERE dbaudiobook_authors.dbauthor_id = ? AND dbaudiobooks.series_name != ''",
			"SELECT DISTINCT series_name FROM dbaudiobooks JOIN dbaudiobook_authors ON dbaudiobooks.id = dbaudiobook_authors.dbaudiobook_id WHERE dbaudiobook_authors.dbauthor_id = ? AND dbaudiobooks.series_name != ''",
			&row.Num,
		)
		for seriesNameIndex := range seriesNames {
			if logger.CheckContextEnded(ctx) != nil {
				break
			}

			p.e.SearchFor = seriesNames[seriesNameIndex]
			s.searchindexers(ctx, false, p)
			logger.Logtype("info", 3).
				Str("author", row.Str).
				Str("series", seriesNames[seriesNameIndex]).
				Msg("Searching by series name")
		}
	}

	// For music, also search by series name if the artist has any
	if cfgp.IsType == config.MediaTypeMusic {
		seriesNames := database.Getrowssize[string](
			false,
			"SELECT count(DISTINCT series_name) FROM dbalbums JOIN dbalbum_artists ON dbalbums.id = dbalbum_artists.dbalbum_id WHERE dbalbum_artists.dbartist_id = ? AND dbalbums.series_name != ''",
			"SELECT DISTINCT series_name FROM dbalbums JOIN dbalbum_artists ON dbalbums.id = dbalbum_artists.dbalbum_id WHERE dbalbum_artists.dbartist_id = ? AND dbalbums.series_name != ''",
			&row.Num,
		)
		for seriesNameIndex2 := range seriesNames {
			if logger.CheckContextEnded(ctx) != nil {
				break
			}

			p.e.SearchFor = seriesNames[seriesNameIndex2]
			s.searchindexers(ctx, false, p)
			logger.Logtype("info", 3).
				Str("artist", row.Str).
				Str("series", seriesNames[seriesNameIndex2]).
				Msg("Searching by series name")
		}
	}

	// Process results
	if atomic.LoadInt32(&s.Done) != 0 || len(s.Raw.Arr) >= 1 {
		s.processSearchResults(true, "", nil, quality, nil)

		logger.Logtype("info", 2).
			Str("name", row.Str).
			Int(logger.StrAccepted, len(s.Accepted)).
			Int(logger.StrDenied, len(s.Denied)).
			Msg("Ended artist/author search")
	}

	return nil
}

// Getpriobyfiles returns the minimum priority of existing files for the given media
// ID, and optionally returns a slice of file paths for existing files below
// the given wanted priority. If isType is true it will look up series IDs instead of media IDs.
// If id is nil it will return 0 priority.
// If useall is true it will include files marked as deleted.
// calcPrioFromFiles is the shared loop for Getpriobyfiles and GetpriobyfilesAudio.
// n is the number of entries; prio(i) and loc(i) return the priority and file path
// for entry i.
func calcPrioFromFiles(
	n int,
	wantedprio int,
	getold bool,
	prio func(i int) int,
	loc func(i int) string,
) (int, []string) {
	if n == 0 {
		return 0, nil
	}

	collectOldFiles := getold && wantedprio != -1

	var oldf []string

	if collectOldFiles {
		oldf = make([]string, 0, n)
	}

	// Seed from the first element so the accumulator is not clamped at 0.
	// Files with negative priorities (e.g. from reorder rules) would otherwise
	// never update a zero-initialised accumulator, making MinimumPriority appear
	// unset and bypassing the upgrade check entirely.
	minPrio := prio(0)
	if collectOldFiles && wantedprio > minPrio {
		oldf = append(oldf, loc(0))
	}

	for iteration := 1; iteration < n; iteration++ {
		p := prio(iteration)

		if p > minPrio {
			minPrio = p
		}

		if collectOldFiles && wantedprio > p {
			oldf = append(oldf, loc(iteration))
		}
	}

	if !collectOldFiles {
		return minPrio, nil
	}

	return minPrio, oldf
}

// Getpriobyfiles returns the highest priority of the entry's video files and,
// with getold, their paths when wantedprio is above it. If wantedprio is -1
// it will not return any file paths.
//
// Optimized: Cached condition checks outside the loop to avoid repeated evaluation.
func Getpriobyfiles(
	isType uint,
	id *uint,
	useall bool,
	wantedprio int,
	qualcfg *config.QualityConfig,
	getold bool,
) (int, []string) {
	if qualcfg == nil || id == nil || *id == 0 {
		return 0, nil
	}

	arr := database.Getrowssize[database.FilePrio](
		false,
		mtstrings.GetStringsMap(isType, logger.DBCountFilesByMediaID),
		mtstrings.GetStringsMap(isType, logger.DBFilePrioFilesByID),
		id,
	)

	if len(arr) == 0 {
		return 0, nil
	}

	return calcPrioFromFiles(len(arr), wantedprio, getold,
		func(i int) int { return calculateFilePriority(&arr[i], qualcfg, useall) },
		func(i int) string { return arr[i].Location },
	)
}

// withPending folds the pending downloads of list entry id (sent to a client,
// not yet organized - see downloadstate.PendingFor) into minPrio, the priority
// of its files with 0 meaning none. Until the structure job has organized a
// download its files are not in the *_files tables, so without this every
// search in between sees the entry as missing and grabs it again. ok is false
// when a pending download's quality is unknown (audio types, or ids missing
// from the profile): the entry must then not be grabbed at all.
func withPending(
	isType uint,
	id *uint,
	minPrio int,
	qualcfg *config.QualityConfig,
) (prio int, ok bool) {
	if id == nil || *id == 0 || qualcfg == nil {
		return minPrio, true
	}

	pending := downloadstate.PendingFor(isType, id)
	if len(pending) == 0 {
		return minPrio, true
	}

	if !mediatype.SupportsVideoFile(isType) {
		return minPrio, false
	}

	prio = minPrio

	for pendingIndex := range pending {
		p := calculateFilePriority(&database.FilePrio{
			ResolutionID: pending[pendingIndex].ResolutionID,
			QualityID:    pending[pendingIndex].QualityID,
			CodecID:      pending[pendingIndex].CodecID,
			AudioID:      pending[pendingIndex].AudioID,
		}, qualcfg, false)
		if p == 0 {
			return minPrio, false
		}

		// Priorities can be negative (reorder rules), so 0 is "nothing yet",
		// not a floor.
		if prio == 0 || p > prio {
			prio = p
		}
	}

	return prio, true
}

// calculateFilePriority determines the priority of a file based on its resolution, quality, codec, audio attributes,
// and optional special attributes like 'proper', 'extended', or 'repack' flags.
// The priority is calculated using quality configuration settings and can consider all attributes or
// selectively use specific attributes based on configuration.
// Returns an integer representing the file's priority, with optional bonuses for special attributes.
func calculateFilePriority(
	file *database.FilePrio,
	qualcfg *config.QualityConfig,
	useall bool,
) int {
	if file == nil || qualcfg == nil {
		return 0
	}

	var r, q, a, c uint

	if useall {
		r, q, c, a = file.ResolutionID, file.QualityID, file.CodecID, file.AudioID
	} else {
		if qualcfg.UseForPriorityResolution {
			r = file.ResolutionID
		}

		if qualcfg.UseForPriorityQuality {
			q = file.QualityID
		}

		// Codec and audio are intentionally excluded from the upgrade-check path
		// (useall=false) for movies/series. Only resolution+quality determine
		// whether a release is a genuine upgrade; a different audio track or codec
		// must not trigger a re-download.
	}

	// Try wanted priorities first, then the full table - one snapshot-consistent call.
	prio, found := parser.FindPriorityValue(r, q, c, a, 0, qualcfg)
	if !found {
		logger.Logtype("debug", 2).
			Str("in", qualcfg.Name).
			Str("searched for", parser.BuildPrioStr(file.ResolutionID, file.QualityID, file.CodecID, file.AudioID, 0)).
			Msg("prio not found")

		return 0
	}

	// Add bonuses for special attributes
	if qualcfg.UseForPriorityOther || useall {
		if file.Proper {
			prio += 5
		}

		if file.Extended {
			prio += 2
		}

		if file.Repack {
			prio++
		}
	}

	return prio
}

// GetpriobyfilesAudio returns the highest priority and old file locations for
// non-video media (music/audiobooks, and books with their own format scorer).
// It calculates priority based on audio attributes: format, bitrate, sample rate, and bit depth.
// If useall is true it will include all files. If wantedprio is -1 it will not return any file paths.
func GetpriobyfilesAudio(
	isType uint,
	id *uint,
	useall bool,
	wantedprio int,
	qualcfg *config.QualityConfig,
	getold bool,
) (int, []string) {
	if qualcfg == nil || id == nil || *id == 0 {
		return 0, nil
	}

	arr := database.Getrowssize[database.AudioFilePrio](
		false,
		mtstrings.GetStringsMap(isType, logger.DBCountFilesByMediaID),
		mtstrings.GetStringsMap(isType, logger.DBAudioFilePrioFilesByID),
		id,
	)

	if len(arr) == 0 {
		return 0, nil
	}

	score := func(i int) int { return calculateAudioFilePriority(&arr[i], qualcfg, useall) }
	if isType == config.MediaTypeBook {
		// Books are scored on the release scale (parser.BookFormatPriority);
		// the audio-format table knows no ebook formats and returned ~0.
		score = func(i int) int { return parser.BookFormatPriority(arr[i].Format) }
	}

	if isType == config.MediaTypeComic {
		score = func(i int) int { return parser.ComicFormatPriority(arr[i].Format) }
	}

	return calcPrioFromFiles(len(arr), wantedprio, getold, score,
		func(i int) string { return arr[i].Location },
	)
}

// AudioFilesPriority returns the highest priority among files, scored exactly
// like GetpriobyfilesAudio scores database rows. It lets callers score files
// that are not in the database yet (e.g. an incoming album) on the same scale.
func AudioFilesPriority(files []database.AudioFilePrio, qualcfg *config.QualityConfig) int {
	if len(files) == 0 || qualcfg == nil {
		return 0
	}

	prio, _ := calcPrioFromFiles(len(files), -1, false,
		func(i int) int { return calculateAudioFilePriority(&files[i], qualcfg, false) },
		func(i int) string { return files[i].Location },
	)

	return prio
}

// calculateAudioFilePriority determines the priority of an audio file based on format, bitrate,
// sample rate, and bit depth using the qualities table (type 5) for format priority.
func calculateAudioFilePriority(
	file *database.AudioFilePrio,
	qualcfg *config.QualityConfig,
	useall bool,
) int {
	if file == nil || qualcfg == nil {
		return 0
	}

	// Look up audio format ID from qualities table
	var audioformat uint

	if qualcfg.UseForPriorityAudioFormat || useall {
		audioformat = database.GetAudioFormatID(file.Format)
	}

	// Use the same priority lookup as movies (resolution/quality/codec/audio all 0 for audio media)
	prio, _ := parser.FindPriorityValue(0, 0, 0, 0, audioformat, qualcfg)

	// Bitrate bonus modifier
	if qualcfg.UseForPriorityAudioBitrate || useall {
		prio += calculateAudioBitratePriorityFromFile(file.Bitrate, file.Format)
	}

	// prefer_lossless: scored as for releases, or every lossless repost
	// would outrank the lossless file it replaces.
	if qualcfg.PreferLossless && parser_v2.IsLosslessFormat(file.Format) {
		prio += parser.LosslessPriorityBonus
	}

	// Bit depth bonus for hi-res audio (24-bit, 32-bit)
	if file.BitDepth >= 24 {
		prio += (file.BitDepth - 16)
	}

	// Sample rate bonus for hi-res audio (above 44.1kHz)
	if file.SampleRate > 44100 {
		if file.SampleRate >= 96000 {
			prio += 10
		} else if file.SampleRate >= 48000 {
			prio += 5
		}
	}

	return prio
}

// calculateAudioBitratePriorityFromFile returns priority bonus based on audio bitrate.
func calculateAudioBitratePriorityFromFile(bitrate int, format string) int {
	// For lossless formats, bitrate varies with content, so give a small bonus
	if parser_v2.IsLosslessFormat(format) {
		return 5
	}

	// For lossy formats, higher bitrate = better quality
	switch {
	case bitrate >= 320:
		return 30 // 320kbps (highest common MP3)
	case bitrate >= 256:
		return 25 // 256kbps
	case bitrate >= 192:
		return 20 // 192kbps
	case bitrate >= 160:
		return 15 // 160kbps
	case bitrate >= 128:
		return 10 // 128kbps
	case bitrate > 0:
		return 5 // Low bitrate
	}

	return 0
}

// validateBasicEntry performs basic validation on an entry.
func (s *ConfigSearcher) validateBasicEntry(entry *apiexternal_v2.Nzbwithprio) bool {
	if entry.NZB.DownloadURL == "" {
		s.logdenied("no url", entry)

		return false
	}

	if entry.NZB.Title == "" {
		s.logdenied("no title", entry)

		return false
	}

	entry.NZB.Title = logger.Trim(entry.NZB.Title, ' ')
	if len(entry.NZB.Title) <= 3 {
		s.logdenied("short title", entry)

		return false
	}

	return true
}

// setupIndexerConfig creates a custom indexer configuration.
func setupIndexerConfig(listentry *config.MediaListsConfig) (*config.IndexersConfig, error) {
	template := config.GetSettingsIndexer(listentry.TemplateList)
	if template == nil {
		return nil, fmt.Errorf("indexer config %q: %w", listentry.TemplateList, logger.ErrNotFound)
	}

	customindexer := *template

	customindexer.Name = listentry.TemplateList
	customindexer.Customrssurl = listentry.CfgList.URL
	customindexer.URL = listentry.CfgList.URL
	customindexer.MaxEntries = logger.StringToUInt16(listentry.CfgList.Limit)

	return &customindexer, nil
}

// getentryquality returns the quality config for the given entry.
// If the entry is for a movie, it gets the config from the movies database using the movie ID.
// If the entry is for a TV episode, it gets the config from the series database using the episode ID.
// If no ID is set, it returns nil.
func (s *ConfigSearcher) getentryquality(entry *database.ParseInfo) *config.QualityConfig {
	switch {
	case entry.MovieID != 0:
		return database.GetMediaQualityConfig(s.Cfgp, &entry.MovieID)
	case entry.SerieEpisodeID != 0:
		return database.GetMediaQualityConfig(s.Cfgp, &entry.SerieEpisodeID)
	case entry.AlbumID != 0:
		return database.GetMediaQualityConfig(s.Cfgp, &entry.AlbumID)
	case entry.AudiobookID != 0:
		return database.GetMediaQualityConfig(s.Cfgp, &entry.AudiobookID)
	case entry.BookID != 0:
		return database.GetMediaQualityConfig(s.Cfgp, &entry.BookID)
	case entry.ComicID != 0:
		return database.GetMediaQualityConfig(s.Cfgp, &entry.ComicID)
	default:
		return nil
	}
}

// processSearchResults handles the common pattern of processing search results.
func (s *ConfigSearcher) processSearchResults(
	downloadentries bool,
	firstid string,
	url *string,
	quality *config.QualityConfig,
	configPrefix *string,
) {
	if len(s.Raw.Arr) == 0 {
		return
	}

	if firstid != "" {
		addrsshistory(url, &firstid, quality, configPrefix)
	}

	s.searchparse(nil, nil)

	if downloadentries && len(s.Accepted) > 0 {
		s.Download()
	}
}

// getminimumpriority checks the minimum priority configured for the entry's movie or series.
// It sets the MinimumPriority field on the entry based on priorities configured in the quality
// profiles. Returns true to skip the entry if upgrade/search is disabled or priority does not meet
// configured minimum.
func (s *ConfigSearcher) getminimumpriority(
	entry *apiexternal_v2.Nzbwithprio,
	cfgqual *config.QualityConfig,
) bool {
	if entry.MinimumPriority != 0 {
		return false
	}

	// Set temp ID for priority lookup
	if h := mediatype.Get(s.Cfgp.IsType); h != nil {
		h.SetEntryTempID(entry)
	}

	// Use audio priority function for audio media types
	if !mediatype.SupportsVideoFile(s.Cfgp.IsType) {
		entry.MinimumPriority, _ = GetpriobyfilesAudio(
			s.Cfgp.IsType,
			&entry.Info.TempID,
			false,
			-1,
			cfgqual,
			false,
		)
	} else {
		entry.MinimumPriority, _ = Getpriobyfiles(
			s.Cfgp.IsType,
			&entry.Info.TempID,
			false,
			-1,
			cfgqual,
			false,
		)
	}

	var ok bool

	entry.MinimumPriority, ok = withPending(
		s.Cfgp.IsType,
		&entry.Info.TempID,
		entry.MinimumPriority,
		cfgqual,
	)
	if !ok {
		s.logdenied("download pending", entry)

		return true
	}

	// Check upgrade/search permissions
	if entry.MinimumPriority != 0 {
		if entry.DontUpgrade {
			s.logdenied("disabled Upgrade", entry)

			return true
		}
	} else {
		if entry.DontSearch {
			s.logdenied("disabled Search", entry)

			return true
		}
	}

	return false
}

// isExpectedError checks if the given error is a known expected error type.
// It returns true if the error is either "no results" or "wait" error.
func isExpectedError(err error) bool {
	return errors.Is(err, logger.Errnoresults) || errors.Is(err, logger.ErrToWait)
}

// isRateLimitError reports whether err is any rate-limit variant produced by
// the API client. Delegates to logger.IsRateLimitError so all packages share
// one definition of what counts as a rate-limit error.
func isRateLimitError(err error) bool {
	return logger.IsRateLimitError(err)
}
