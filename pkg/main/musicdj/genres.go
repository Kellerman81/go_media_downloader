package musicdj

import (
	"math/bits"
	"slices"
	"strings"
)

// Genre is a set of genre families: tags name thousands of genres in many
// spellings, the families are what a playlist chooses from and what tells
// how close two songs are. The bits are stored: only add at the end.
type Genre uint32

const (
	Pop Genre = 1 << iota
	Rock
	Metal
	Punk
	Indie
	HipHop
	Soul
	Disco
	Dance
	Electronic
	Trance
	Chill
	Jazz
	Blues
	Classical
	Country
	Folk
	Reggae
	Latin
	Schlager
	Soundtrack
	Christmas
	Kids
	Spoken
	World
	Oldies
)

// Family is a genre family with its ID, name and what tags contain.
type Family struct {
	Genre Genre
	ID    string
	Name  string
	words []string
	// near are the families that go well with it.
	near Genre
}

// Families are the genre families in the order they are offered.
var Families = []Family{
	{Pop, "pop", "Pop", []string{"pop", "top 40", "charts", "boy band"}, Dance | Disco | Soul | Indie | Schlager | Oldies | Rock},
	{Rock, "rock", "Rock", []string{"rock", "aor", "grunge", "britpop", "new wave"}, Metal | Punk | Indie | Blues | Pop | Oldies | Country},
	{Metal, "metal", "Metal", []string{"metal", "hardcore punk", "metalcore", "djent"}, Rock | Punk},
	{Punk, "punk", "Punk", []string{"punk", "ska", "emo"}, Rock | Metal | Indie},
	{Indie, "indie", "Indie & Alternative", []string{"indie", "alternative", "alternrock", "shoegaze", "britpop"}, Rock | Pop | Punk | Folk},
	{HipHop, "hiphop", "Hip-Hop & Rap", []string{"hip hop", "rap", "trap", "grime", "gangsta"}, Soul | Dance | Reggae},
	{Soul, "soul", "R&B, Soul & Funk", []string{"r&b", "rnb", "rhythm and blues", "soul", "funk", "motown", "gospel", "urban"}, HipHop | Disco | Pop | Blues | Jazz},
	{Disco, "disco", "Disco", []string{"disco", "boogie", "italo"}, Dance | Soul | Pop | Oldies},
	{Dance, "dance", "Dance & House", []string{"dance", "house", "club", "edm", "hands up", "eurobeat", "garage"}, Electronic | Trance | Disco | Pop},
	{Electronic, "electronic", "Electronic", []string{"electro", "techno", "synth", "drum and bass", "drum & bass", "dubstep", "breakbeat", "industrial", "idm", "jungle", "ebm"}, Dance | Trance | Chill},
	{Trance, "trance", "Trance", []string{"trance", "hardstyle", "goa", "psytrance"}, Dance | Electronic},
	{Chill, "chill", "Chill-out & Ambient", []string{"chill", "ambient", "lounge", "downtempo", "trip hop", "new age", "easy listening", "meditation", "lo fi"}, Electronic | Jazz | Classical | Soul},
	{Jazz, "jazz", "Jazz & Swing", []string{"jazz", "swing", "big band", "bebop", "bossa nova"}, Blues | Soul | Chill | Oldies},
	{Blues, "blues", "Blues", []string{"blues"}, Rock | Jazz | Soul | Country},
	{Classical, "classical", "Classical", []string{"classic", "klassik", "opera", "baroque", "orchestra", "symphon", "piano", "chamber"}, Soundtrack | Chill},
	{Country, "country", "Country", []string{"country", "americana", "bluegrass", "honky tonk"}, Folk | Rock | Blues},
	{Folk, "folk", "Folk & Songwriter", []string{"folk", "singer", "songwriter", "liedermacher", "acoustic", "celtic", "chanson"}, Country | Indie | World},
	{Reggae, "reggae", "Reggae", []string{"reggae", "dub", "dancehall", "ska"}, HipHop | Latin | World},
	{Latin, "latin", "Latin", []string{"latin", "salsa", "reggaeton", "bachata", "samba", "tango", "bossa nova", "merengue", "flamenco"}, Reggae | Dance | World | Pop},
	{Schlager, "schlager", "Schlager & Party", []string{"schlager", "volksmusik", "karneval", "apres ski", "deutschpop", "ndw", "neue deutsche welle"}, Pop | Oldies | Disco},
	{Soundtrack, "soundtrack", "Soundtrack & Musical", []string{"soundtrack", "score", "musical", "film", "ost", "game"}, Classical | Pop},
	{Christmas, "christmas", "Christmas", []string{"christmas", "xmas", "weihnacht", "holiday", "noel"}, 0},
	{Kids, "kids", "Children's music", []string{"children", "kinder", "kids"}, 0},
	{Spoken, "spoken", "Spoken word", []string{"spoken", "speech", "horspiel", "hörspiel", "hoerspiel", "horbuch", "hörbuch", "audiobook", "comedy", "podcast", "sound effect"}, 0},
	{World, "world", "World music", []string{"world", "weltmusik", "ethnic", "afro", "african", "arab", "indian", "turk", "balkan", "asian"}, Folk | Latin | Reggae},
	{Oldies, "oldies", "Oldies & Rock 'n' Roll", []string{"oldies", "rock and roll", "rock & roll", "rock n roll", "rockabilly", "doo wop", "evergreen", "50s", "60s"}, Rock | Pop | Schlager | Jazz},
}

// christmasWords in the title or album make a song a Christmas song, with
// or without the genre.
var christmasWords = []string{
	"christmas", "xmas", "x-mas", "weihnacht", "santa claus", "jingle bell", "silent night", "stille nacht",
	"holy night", "let it snow", "winter wonderland", "rudolph the", "feliz navidad", "navidad", "drummer boy",
	"o tannenbaum", "white xmas", "sleigh ride", "fröhliche", "noël", "joy to the world", "deck the hall",
}

// GenreOf returns the families of genre tags ("Pop, Synth-Pop/Rock").
func GenreOf(tags string) Genre {
	var out Genre

	tags = strings.NewReplacer("-", " ", "'", "").Replace(strings.ToLower(tags))

	for tag := range strings.FieldsFuncSeq(
		tags,
		func(r rune) bool { return r == ',' || r == ';' || r == '/' || r == '|' || r == 0 },
	) {
		tag = strings.Join(strings.Fields(tag), " ")

		for i := range Families {
			if slices.ContainsFunc(Families[i].words, func(w string) bool { return hasWord(tag, w) }) {
				out |= Families[i].Genre
			}
		}

		// "classic rock" isn't classical.
		if out&Classical != 0 && strings.HasPrefix(tag, "classic ") {
			out &^= Classical
		}
	}

	return out
}

// hasWord reports whether a word of the tag starts with w; short words
// must match as a whole ("rap" isn't in "rapture"), at the end of one some do ("krautrock").
func hasWord(tag, w string) bool {
	for at := 0; ; {
		i := strings.Index(tag[at:], w)
		if i < 0 {
			return false
		}

		start, end := at+i, at+i+len(w)
		if (start == 0 || tag[start-1] == ' ' || w == "metal" || w == "rock" || w == "pop" || w == "folk") &&
			(len(w) > 4 || end == len(tag) || tag[end] == ' ') {
			return true
		}

		at = end
	}
}

// IsChristmas reports whether a title or album names Christmas.
func IsChristmas(text string) bool {
	text = strings.ToLower(text)
	return slices.ContainsFunc(christmasWords, func(w string) bool { return strings.Contains(text, w) })
}

// ParseGenres are the families of IDs.
func ParseGenres(ids []string) Genre {
	var out Genre

	for i := range Families {
		if slices.Contains(ids, Families[i].ID) {
			out |= Families[i].Genre
		}
	}

	return out
}

// Near are the families that go well with g, with g itself.
func (g Genre) Near() Genre {
	out := g

	for i := range Families {
		if g&Families[i].Genre != 0 {
			out |= Families[i].near
		}
	}

	return out
}

// Names are the names of the families.
func (g Genre) Names() []string {
	var out []string

	for i := range Families {
		if g&Families[i].Genre != 0 {
			out = append(out, Families[i].Name)
		}
	}

	return out
}

// gap is how far two sets are apart: 0 the same, 1 nothing in common.
func (g Genre) gap(o Genre) float64 {
	switch {
	case g == 0 || o == 0:
		return 0.5
	case g&o != 0:
		return 0.25 * (1 - float64(bits.OnesCount32(uint32(g&o)))/float64(bits.OnesCount32(uint32(g|o))))
	case g.Near()&o != 0:
		return 0.5
	}

	return 1
}

// IDs are the IDs of the families.
func (g Genre) IDs() []string {
	var out []string

	for i := range Families {
		if g&Families[i].Genre != 0 {
			out = append(out, Families[i].ID)
		}
	}

	return out
}
