package api

import (
	"context"
	"os"
	"time"
)

// The singers' songs are prepared from the sign-up on: an AI service takes
// the vocals out (minutes per song), and the lyrics are found or recognized.
// A singer is called on stage only with both (partyRequest.prep).

// The state of a singer's song, of its instrumental and of its lyrics.
const (
	singWaits  = ""
	singAgain  = "again" // the host wants another try
	singWorks  = "working"
	singReady  = "ready"
	singFailed = "failed"
	singNoText = "nolyrics" // prep only
)

// prep is whether the singer can start.
func (r *partyRequest) prep() string {
	switch {
	case r.words == singFailed:
		return singNoText
	case r.stem == singFailed:
		return singFailed
	case r.words == singReady && r.stem == singReady:
		return singReady
	}

	return singWorks
}

// prepare starts what isn't running yet of the two workers, one for the
// instrumentals and one for the lyrics. Each takes the accepted singers in
// their order, so the next one on stage is ready first. The lock is held by
// the caller.
func (p *party) prepare() {
	if !p.separating {
		p.separating = true

		go p.work(&p.separating, func(r *partyRequest) *string { return &r.stem }, singerStem)
	}

	if !p.finding {
		p.finding = true

		go p.work(&p.finding, func(r *partyRequest) *string { return &r.words }, singerLyrics)
	}
}

// work prepares one part of the singers' songs until none waits.
func (p *party) work(
	running *bool,
	part func(*partyRequest) *string,
	do func(ctx context.Context, s *partySong, again bool) bool,
) {
	for {
		parties.Lock()

		var next *partyRequest

		if partyByToken(p.token, time.Now()) == p {
			for _, r := range p.queue(true) {
				if state := *part(r); r.state == partyQueued && (state == singWaits || state == singAgain) {
					next = r

					break
				}
			}
		}

		if next == nil {
			*running = false

			parties.Unlock()

			return
		}

		again := *part(next) == singAgain
		song := next.partySong
		*part(next) = singWorks

		parties.Unlock()

		ctx, cancel := context.WithCancel(context.Background())
		go p.watch(ctx, cancel, next)

		ok := do(ctx, &song, again)

		cancel()
		parties.Lock()

		*part(next) = singFailed
		if ok {
			*part(next) = singReady
		}

		parties.Unlock()
	}
}

// watch stops the work on a song nobody sings any more.
func (p *party) watch(ctx context.Context, cancel context.CancelFunc, r *partyRequest) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}

		parties.Lock()

		gone := partyByToken(p.token, time.Now()) != p || p.request(r.no) != r || !r.open()

		parties.Unlock()

		if gone {
			cancel()

			return
		}
	}
}

// singerStem separates the song. Without a separation service ffmpeg's
// filter takes the vocals out while it plays, which needs a stereo mix.
func singerStem(ctx context.Context, s *partySong, again bool) bool {
	if again {
		karaokeForget(karaokeStemPath(s.loc))
	}

	for {
		stem, state, service := planKaraokeStem(s.loc, true)

		switch {
		case service != "":
			if separateKaraoke(ctx, service, s.loc, stem) != nil {
				return false
			}
		case state == karaokeReady:
			// cache_keep_days counts from here: it mustn't go before it plays.
			now := time.Now()
			_ = os.Chtimes(stem, now, now)

			return true
		case state == karaokeWorking:
			// The player or the precache job is at it.
			select {
			case <-ctx.Done():
				return false
			case <-time.After(2 * time.Second):
			}
		case state == karaokeOff && stem == "" && karaokeStemPath(s.loc) != "":
			p, err := probeMedia(ctx, s.loc)

			return err == nil && karaokeStereo(p)
		default:
			return false
		}
	}
}

// karaokeForget drops a failed separation, so it is tried again at once.
func karaokeForget(stem string) {
	if v, ok := karaokeJobs.Load(stem); ok {
		if job, ok := v.(karaokeJob); ok && job.state == karaokeFailed {
			karaokeJobs.CompareAndDelete(stem, v)
		}
	}
}

// singerLyrics finds the song's lyrics, into the cache the player reads.
func singerLyrics(ctx context.Context, s *partySong, again bool) bool {
	if again {
		karaokeLyricsCache.Delete(s.loc)
	}

	p, err := probeMedia(ctx, s.loc)
	if err != nil {
		return false
	}

	l := loadKaraokeLyrics(ctx, s.loc, playMeta{Title: s.Title, Artist: s.Artist, Album: s.Album}, p.Duration)

	return len(l.Lines) > 0
}
