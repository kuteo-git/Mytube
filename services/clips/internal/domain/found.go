package domain

import "regexp"

// Found is a clip as TikTok lists it, before anybody decided to keep it.
type Found struct {
	Clip
	Ad     bool
	Photos bool
}

const shortest = 5

var selling = regexp.MustCompile(`(?i)(link (ở|o|in) bio|giỏ hàng|gio hang|chốt đơn|freeship|mã giảm|#ad\b|#sponsored|#quangcao|#tiktokshop|#affiliate|#dealhot)`)

// Wanted leaves out what nobody opened the tab for: advertisements, slide
// shows, sales, and what is over in a blink. A length not known is judged once
// the file is here.
func (f Found) Wanted() bool {
	if f.ID == "" || f.Handle == "" || f.Ad || f.Photos || selling.MatchString(f.Caption) {
		return false
	}
	return f.DurationS == 0 || LongEnough(f.DurationS)
}

// LongEnough has no other end: three minutes was a guess, and left out 18% of
// what the followed channels put up (2,633 of 14,818, 2026-12-30).
func LongEnough(seconds float64) bool { return seconds >= shortest }
