package domain

import (
	"regexp"
	"strings"
)

// Genre is a kind of clip, by the key the clients have a word for.
type Genre string

const (
	Animation     Genre = "animation"
	Entertainment Genre = "entertainment"
	Beauty        Genre = "beauty"
	Games         Genre = "games"
	Comedy        Genre = "comedy"
	Life          Genre = "life"
	Drama         Genre = "drama"
	Fashion       Genre = "fashion"
	Food          Genre = "food"
	Sport         Genre = "sport"
	Animals       Genre = "animals"
	News          Genre = "news"
	Cars          Genre = "cars"
	Knowledge     Genre = "knowledge"
	Health        Genre = "health"
	Tech          Genre = "tech"
	Music         Genre = "music"
	Trending      Genre = "trending"
)

// Genres in the order the clients list them.
var Genres = []Genre{
	Music, Comedy, Tech, Knowledge, Games, News, Sport, Food, Entertainment, Drama,
	Animals, Cars, Life, Health, Beauty, Fashion, Animation, Trending,
}

func KnownGenre(key string) bool {
	for _, g := range Genres {
		if string(g) == key {
			return true
		}
	}
	return false
}

// Categories are the tabs of TikTok's explore page. TikTok sends no names with
// them: these were read off the hashtags of 380 clips on 2026-12-28.
var Categories = map[int]Genre{
	100: Animation, 101: Entertainment, 102: Beauty, 103: Games, 104: Comedy, 105: Life,
	106: Life, 107: Life, 108: Drama, 109: Fashion, 110: Comedy, 111: Food, 112: Sport,
	113: Animals, 114: News, 115: Cars, 116: Knowledge, 117: Health, 118: Tech,
	119: Trending, 120: Trending,
}

// Words of a hashtag that say more than the tab it was found under.
var tagged = []struct {
	genre Genre
	tag   *regexp.Regexp
}{
	{Music, regexp.MustCompile(`^(amnhac.*|nhac.*|music|song|songs|cover|karaoke|concert|livemusic|remix|lyrics?)$`)},
	{Tech, regexp.MustCompile(`^(ai|chatgpt|claude|gemini|openai|congnghe|technology|tech|iphone.*|android)$`)},
	{Drama, regexp.MustCompile(`^(truyenma|kechuyen|kechuyendemkhuya|truyenaudio|audiotruyen|storytime|phimngan)$`)},
	{Games, regexp.MustCompile(`^(gaming|game|games|gamer|lienquanmobile|freefire|minecraft|roblox|valorant)$`)},
}

var hashtag = regexp.MustCompile(`#([\p{L}\p{N}_]+)`)

// GenreOf reads a clip's genre off its hashtags, else the tab it came under.
func GenreOf(under Genre, caption string) Genre {
	for _, m := range hashtag.FindAllStringSubmatch(strings.ToLower(caption), -1) {
		for _, t := range tagged {
			if t.tag.MatchString(m[1]) {
				return t.genre
			}
		}
	}
	return under
}

// The library's topics and YouTube's categories, as genres of clips. Film &
// Animation is mostly series and films here, and seldom anime.
var ofTopic = map[string]Genre{
	"tech": Tech, "ai": Tech, "science & technology": Tech, "gaming": Games,
	"music": Music, "vietnamese music": Music, "comedy": Comedy, "education": Knowledge,
	"news & politics": News, "sports": Sport, "film & animation": Drama,
	"pets & animals": Animals, "autos & vehicles": Cars, "travel & events": Food,
	"howto & style": Beauty, "entertainment": Entertainment,
}
