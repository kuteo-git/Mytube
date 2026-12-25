package api

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	// momentPattern is 12:34 or 1:02:03, with the "phút" some write after it.
	momentPattern = regexp.MustCompile(`(\d{1,3}):([0-5]\d)(?::([0-5]\d))?(?: phút)?`)
	// hourBefore and hourAfter are what makes a 12:34 the hour of a day.
	hourBefore = regexp.MustCompile(`(?i)(?:bây giờ|hiện tại|hiện giờ|giờ)(?: (?:đang|đã|mới|là|khoảng|tầm))*\s*$`)
	hourAfter  = regexp.MustCompile(`(?i)^\s*(?:giờ|h|am|pm|sáng|trưa|chiều|tối|đêm|khuya|hôm nay|ngày mai|ngày \d+)(?:[^\p{L}]|$)`)
	// dayTalk is a sentence about the day outside, whose times are hours, and
	// videoTalk one about a video, whose times are not, whatever happens in it.
	dayTalk     = regexp.MustCompile(`(?i)mưa|nắng|tạnh|dự báo|(?:cúp|cắt|mất|có) điện|lịch|bắt đầu lúc|khởi chiếu|phát sóng|hôm nay|ngày mai|ngày mốt|(?:sáng|trưa|chiều|tối|đêm) (?:nay|mai|mốt|qua)|\d{1,2}/\d{1,2}`)
	videoTalk   = regexp.MustCompile(`(?i)đoạn|mốc|khúc|cảnh|video|phụ đề|đang ở|dừng ở|xem (?:tới|đến)|nghe (?:tới|đến)`)
	sentenceEnd = regexp.MustCompile(`[.!?]\s|\n`)

	rangeLink = regexp.MustCompile(`(?i)^\s*(?:đến|tới|-|–)\s*$`)
)

// spokenMoments is an answer of the agent's with its moments of a video in
// words: the synthesiser reads every 12:10 as ten past twelve, and an answer's
// is nearly always twelve minutes in. The hour of a day is left to it.
//
// Not part of spokenForm, which a video's lines go through too: a subtitle's
// 8:28 is nearly always the hour.
func spokenMoments(text string) string {
	found := momentPattern.FindAllStringSubmatchIndex(text, -1)
	hours := make([]bool, len(found)+1)
	// From the last to the first: "từ 8:00 đến 11:30 sáng" says only of its
	// second time that it is an hour.
	for i := len(found) - 1; i >= 0; i-- {
		m := found[i]
		linked := i+1 < len(found) && rangeLink.MatchString(text[m[1]:found[i+1][0]])
		hours[i] = (linked && hours[i+1]) || (m[6] < 0 &&
			(hourBefore.MatchString(text[:m[0]]) || hourAfter.MatchString(text[m[1]:]) || saysTheDay(text, m[0], m[1])))
	}
	var out strings.Builder
	at := 0
	for i, m := range found {
		if hours[i] || !standsAlone(text, m[0], m[1]) {
			continue
		}
		out.WriteString(text[at:m[0]])
		first, second := text[m[2]:m[3]], text[m[4]:m[5]]
		if m[6] < 0 {
			out.WriteString(inUnits("0", first, second))
		} else {
			out.WriteString(inUnits(first, second, text[m[6]:m[7]]))
		}
		at = m[1]
	}
	out.WriteString(text[at:])
	return out.String()
}

// saysTheDay reports whether the sentence around text[from:to] is about the
// day outside: a power cut "từ 7:30 đến 16:30", rain at 15:30.
func saysTheDay(text string, from, to int) bool {
	if ends := sentenceEnd.FindAllStringIndex(text[:from], -1); ends != nil {
		text, to = text[ends[len(ends)-1][1]:], to-ends[len(ends)-1][1]
	}
	if end := sentenceEnd.FindStringIndex(text[to:]); end != nil {
		text = text[:to+end[0]]
	}
	return dayTalk.MatchString(text) && !videoTalk.MatchString(text)
}

// standsAlone is false for digits cut out of something longer: a version, a
// verse, an address.
func standsAlone(text string, from, to int) bool {
	joins := func(s string) bool { return s != "" && strings.ContainsAny(s[:1], ".,:0123456789") }
	if from > 0 && joins(text[from-1:]) {
		return false
	}
	return to >= len(text) || !joins(text[to:]) || to+1 >= len(text) || !strings.ContainsAny(text[to+1:to+2], "0123456789")
}

func inUnits(hours, minutes, seconds string) string {
	var said []string
	for _, part := range []struct{ digits, unit string }{{hours, "giờ"}, {minutes, "phút"}, {seconds, "giây"}} {
		if n, _ := strconv.Atoi(part.digits); n > 0 {
			said = append(said, strconv.Itoa(n)+" "+part.unit)
		}
	}
	if said == nil {
		return "0 giây"
	}
	return strings.Join(said, " ")
}
