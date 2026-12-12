// Package plex reads the household's Plex Media Server, which owns the film
// library: what is in it, its metadata and artwork, and the transcoder.
//
// Everything Plex sends is parsed here into the types below, so nothing past
// this package knows Plex's wire names, and the token never leaves it.
package plex

import (
	"strings"
	"time"
)

// Kind is what a Plex item is.
type Kind string

const (
	KindMovie   Kind = "movie"
	KindShow    Kind = "show"
	KindSeason  Kind = "season"
	KindEpisode Kind = "episode"
)

// Section is one library: a folder of movies or of shows.
type Section struct {
	ID    string
	Kind  Kind
	Title string
	// Roots are the folders the library reads, the only places a film's file
	// may be served from.
	Roots []string
}

// Item is a movie, a show, a season or an episode. A field a kind does not
// carry is its zero value: a movie has no Season, a show no Media.
type Item struct {
	Key string
	// GUID is Plex's own name for the title ("plex://movie/5d77..."), the
	// same in every library: what its metadata service is asked by.
	GUID          string
	Kind          Kind
	Title         string
	OriginalTitle string
	Summary       string
	Tagline       string
	ContentRating string
	Year          int
	Released      string
	Duration      time.Duration
	Thumb         string
	Art           string
	AddedAt       time.Time
	UpdatedAt     time.Time
	Genres        []string
	Directors     []string
	Cast          []Person
	Ratings       []Rating

	// Index is the season's number for a season and the episode's for an
	// episode. Season is the episode's season number.
	Index  int
	Season int

	// The show an episode or season belongs to, and an episode's season.
	ShowKey     string
	ShowTitle   string
	ShowThumb   string
	ShowArt     string
	SeasonKey   string
	SeasonThumb string

	// Episodes in a show or season; Children is its seasons.
	EpisodeCount int
	Children     int

	Media []Media
}

// Person is somebody in the cast or crew.
type Person struct {
	Name  string
	Role  string
	Photo string
}

// RatingSource names where a score came from.
type RatingSource string

const (
	RatingIMDb       RatingSource = "imdb"
	RatingCritics    RatingSource = "rt-critics"
	RatingAudience   RatingSource = "rt-audience"
	RatingTMDb       RatingSource = "tmdb"
	ratingSourceNone RatingSource = ""
)

// Rating is one score out of ten.
type Rating struct {
	Source RatingSource
	Value  float64
}

// Media is one version of a film.
type Media struct {
	ID         int
	Width      int
	Height     int
	VideoCodec string
	AudioCodec string
	Parts      []Part
}

// Part is one file of a version; a film is almost always one part.
type Part struct {
	ID      int
	File    string
	Size    int64
	Streams []Stream
}

// StreamType is what a stream inside a file carries.
type StreamType int

const (
	StreamVideo    StreamType = 1
	StreamAudio    StreamType = 2
	StreamSubtitle StreamType = 3
)

// Stream is one track inside a file.
type Stream struct {
	ID       int
	Type     StreamType
	Codec    string
	Language string // BCP-47 primary tag, "vi", "en"; empty when unknown
	Title    string
	Display  string
	// Index is the stream's position in the container, what ffmpeg calls 0:N.
	Index    int
	Default  bool
	Selected bool
	Forced   bool
	// External is a subtitle file beside the video rather than inside it, and
	// File is where it is.
	External bool
	File     string
}

// FirstPart is the file a film plays from, and false when Plex lists none.
func (it Item) FirstPart() (Part, bool) {
	for _, m := range it.Media {
		for _, p := range m.Parts {
			return p, true
		}
	}
	return Part{}, false
}

// --- wire --------------------------------------------------------------------

type container struct {
	MediaContainer struct {
		Metadata  []wireItem    `json:"Metadata"`
		Directory []wireSection `json:"Directory"`
	} `json:"MediaContainer"`
}

type wireSection struct {
	Key      string `json:"key"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Location []struct {
		Path string `json:"path"`
	} `json:"Location"`
}

type wireTag struct {
	Tag   string `json:"tag"`
	Role  string `json:"role"`
	Thumb string `json:"thumb"`
}

type wireRating struct {
	Image string  `json:"image"`
	Value float64 `json:"value"`
	Type  string  `json:"type"`
}

type wireItem struct {
	RatingKey             string       `json:"ratingKey"`
	GUID                  string       `json:"guid"`
	// Declared only so the list of outside ids a full item also sends as
	// "Guid" lands here: matched case-insensitively, it went into GUID and
	// failed every film's page (the same trap as "rating" below).
	OutsideIDs []struct {
		ID string `json:"id"`
	} `json:"Guid"`
	Type                  string       `json:"type"`
	Title                 string       `json:"title"`
	OriginalTitle         string       `json:"originalTitle"`
	Summary               string       `json:"summary"`
	Tagline               string       `json:"tagline"`
	ContentRating         string       `json:"contentRating"`
	Year                  int          `json:"year"`
	OriginallyAvailableAt string       `json:"originallyAvailableAt"`
	Duration              int64        `json:"duration"`
	Thumb                 string       `json:"thumb"`
	Art                   string       `json:"art"`
	AddedAt               int64        `json:"addedAt"`
	UpdatedAt             int64        `json:"updatedAt"`
	Index                 int          `json:"index"`
	ParentIndex           int          `json:"parentIndex"`
	ParentRatingKey       string       `json:"parentRatingKey"`
	ParentTitle           string       `json:"parentTitle"`
	ParentThumb           string       `json:"parentThumb"`
	GrandparentRatingKey  string       `json:"grandparentRatingKey"`
	GrandparentTitle      string       `json:"grandparentTitle"`
	GrandparentThumb      string       `json:"grandparentThumb"`
	GrandparentArt        string       `json:"grandparentArt"`
	LeafCount             int          `json:"leafCount"`
	ChildCount            int          `json:"childCount"`
	Genre                 []wireTag    `json:"Genre"`
	Director              []wireTag    `json:"Director"`
	Role                  []wireTag    `json:"Role"`
	Rating                []wireRating `json:"Rating"`
	// Declared only so the critics' score Plex also sends as "rating" lands
	// here: encoding/json matches names case-insensitively, and without an
	// exact match the number is decoded into Rating and fails.
	RatingScore float64     `json:"rating"`
	Media       []wireMedia `json:"Media"`
}

type wireMedia struct {
	ID         int        `json:"id"`
	Width      int        `json:"width"`
	Height     int        `json:"height"`
	VideoCodec string     `json:"videoCodec"`
	AudioCodec string     `json:"audioCodec"`
	Part       []wirePart `json:"Part"`
}

type wirePart struct {
	ID     int          `json:"id"`
	File   string       `json:"file"`
	Size   int64        `json:"size"`
	Stream []wireStream `json:"Stream"`
}

type wireStream struct {
	ID                   int    `json:"id"`
	StreamType           int    `json:"streamType"`
	Codec                string `json:"codec"`
	LanguageTag          string `json:"languageTag"`
	LanguageCode         string `json:"languageCode"`
	Title                string `json:"title"`
	DisplayTitle         string `json:"displayTitle"`
	ExtendedDisplayTitle string `json:"extendedDisplayTitle"`
	Index                *int   `json:"index"`
	Default              bool   `json:"default"`
	Selected             bool   `json:"selected"`
	Forced               bool   `json:"forced"`
	Key                  string `json:"key"`
	File                 string `json:"file"`
}

// --- parse -------------------------------------------------------------------

func parseSections(c container) []Section {
	out := make([]Section, 0, len(c.MediaContainer.Directory))
	for _, d := range c.MediaContainer.Directory {
		kind := Kind(d.Type)
		if kind != KindMovie && kind != KindShow {
			continue
		}
		s := Section{ID: d.Key, Kind: kind, Title: d.Title}
		for _, l := range d.Location {
			s.Roots = append(s.Roots, l.Path)
		}
		out = append(out, s)
	}
	return out
}

func parseItems(c container) []Item {
	out := make([]Item, 0, len(c.MediaContainer.Metadata))
	for _, w := range c.MediaContainer.Metadata {
		out = append(out, parseItem(w))
	}
	return out
}

func parseItem(w wireItem) Item {
	it := Item{
		Key:           w.RatingKey,
		GUID:          w.GUID,
		Kind:          Kind(w.Type),
		Title:         w.Title,
		OriginalTitle: w.OriginalTitle,
		Summary:       w.Summary,
		Tagline:       w.Tagline,
		ContentRating: plainContentRating(w.ContentRating),
		Year:          w.Year,
		Released:      w.OriginallyAvailableAt,
		Duration:      time.Duration(w.Duration) * time.Millisecond,
		Thumb:         w.Thumb,
		Art:           w.Art,
		AddedAt:       unix(w.AddedAt),
		UpdatedAt:     unix(w.UpdatedAt),
		Index:         w.Index,
		EpisodeCount:  w.LeafCount,
		Children:      w.ChildCount,
		Genres:        tags(w.Genre),
		Directors:     tags(w.Director),
		Ratings:       parseRatings(w.Rating),
	}
	switch it.Kind {
	case KindEpisode:
		it.Season = w.ParentIndex
		it.SeasonKey = w.ParentRatingKey
		it.SeasonThumb = w.ParentThumb
		it.ShowKey = w.GrandparentRatingKey
		it.ShowTitle = w.GrandparentTitle
		it.ShowThumb = w.GrandparentThumb
		it.ShowArt = w.GrandparentArt
	case KindSeason:
		it.ShowKey = w.ParentRatingKey
		it.ShowTitle = w.ParentTitle
		it.ShowThumb = w.ParentThumb
	}
	for _, r := range w.Role {
		it.Cast = append(it.Cast, Person{Name: r.Tag, Role: r.Role, Photo: r.Thumb})
	}
	for _, m := range w.Media {
		media := Media{ID: m.ID, Width: m.Width, Height: m.Height, VideoCodec: m.VideoCodec, AudioCodec: m.AudioCodec}
		for _, p := range m.Part {
			part := Part{ID: p.ID, File: p.File, Size: p.Size}
			for _, s := range p.Stream {
				part.Streams = append(part.Streams, parseStream(s))
			}
			media.Parts = append(media.Parts, part)
		}
		it.Media = append(it.Media, media)
	}
	return it
}

func parseStream(s wireStream) Stream {
	out := Stream{
		ID:       s.ID,
		Type:     StreamType(s.StreamType),
		Codec:    s.Codec,
		Language: primaryTag(s.LanguageTag),
		Title:    s.Title,
		Display:  s.ExtendedDisplayTitle,
		Default:  s.Default,
		Selected: s.Selected,
		Forced:   s.Forced,
		External: s.Key != "",
		File:     s.File,
	}
	if out.Display == "" {
		out.Display = s.DisplayTitle
	}
	// A sidecar file has no container index; -1 keeps it from reading as the
	// container's first stream.
	out.Index = -1
	if s.Index != nil {
		out.Index = *s.Index
	}
	return out
}

// parseRatings keeps the four scores the detail page shows, each out of ten.
// Plex names a score by the image it would draw beside it.
func parseRatings(in []wireRating) []Rating {
	var out []Rating
	for _, r := range in {
		source := ratingSourceNone
		switch {
		case strings.HasPrefix(r.Image, "imdb://"):
			source = RatingIMDb
		case strings.HasPrefix(r.Image, "rottentomatoes://") && r.Type == "critic":
			source = RatingCritics
		case strings.HasPrefix(r.Image, "rottentomatoes://"):
			source = RatingAudience
		case strings.HasPrefix(r.Image, "themoviedb://"):
			source = RatingTMDb
		}
		if source == ratingSourceNone || r.Value <= 0 {
			continue
		}
		out = append(out, Rating{Source: source, Value: r.Value})
	}
	return out
}

// plainContentRating drops the country Plex prefixes a local rating with:
// "vn/C18" is shown as "C18", "TV-MA" stays as it is.
func plainContentRating(raw string) string {
	if i := strings.LastIndex(raw, "/"); i >= 0 {
		return raw[i+1:]
	}
	return raw
}

func primaryTag(tag string) string {
	tag = strings.ToLower(tag)
	if i := strings.IndexAny(tag, "-_"); i >= 0 {
		return tag[:i]
	}
	return tag
}

func tags(in []wireTag) []string {
	var out []string
	for _, t := range in {
		out = append(out, t.Tag)
	}
	return out
}

func unix(seconds int64) time.Time {
	if seconds <= 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0).UTC()
}
