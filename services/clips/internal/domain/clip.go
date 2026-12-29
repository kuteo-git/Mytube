// Package domain says what a clip is, what a profile likes, and which clips
// come next. No database, network or framework.
package domain

import (
	"errors"
	"time"
)

var ErrNotFound = errors.New("no such clip")

type Region string

const (
	VN Region = "vn"
	US Region = "us"
	KR Region = "kr"
	JP Region = "jp"
)

// Regions is every country clips are found in, as they are listed to choose
// from; a profile has the first ones until it chooses.
var (
	Regions      = []Region{VN, US, KR, JP}
	firstRegions = []Region{VN}
)

type Reaction int

const (
	NoReaction Reaction = iota
	Like
	Dislike
)

// Clip is a short TikTok video.
// Spare is a clip on the disk that may be deleted.
type Spare struct {
	ID    string
	Bytes int64
	// When it was last watched, or else fetched.
	UsedAt time.Time
	Seen   bool
}

type Clip struct {
	ID          string
	Handle      string
	ChannelName string
	Caption     string
	Genre       Genre
	Region      Region
	Width       int
	Height      int
	DurationS   float64
	Plays       int64
	Likes       int64
	Shares      int64
	Saves       int64
	PublishedAt time.Time
	// On disk, to be played.
	Ready bool
	// Among the tenth of all those found in its region that have most views.
	MostViewed bool
	// The language it is spoken in, as "en", when its captions are kept too.
	CaptionLanguage string
}

// SourceURL is where TikTok shows it.
func (c Clip) SourceURL() string {
	return "https://www.tiktok.com/@" + c.Handle + "/video/" + c.ID
}

// Mark is what one profile left on a clip.
type Mark struct {
	Reaction Reaction
	Saved    bool
	Followed bool
}

type MarkedClip struct {
	Clip
	Mark
}

type View struct {
	UserID   string
	ClipID   string
	WatchedS float64
	Loops    int
	// Picked by its cover, and not dealt.
	Picked bool
}

type Channel struct {
	Handle string
	Name   string
}
