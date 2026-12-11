package api

import (
	"strings"
	"unicode"
)

// spokenAbbreviations are the shorthands a translation writes that the
// synthesiser cannot say. Read letter by letter they come out as nonsense:
// "vl" was heard as "veo". Each is replaced by the words it stands for, the
// way somebody would say them aloud.
//
// Whole words only, matched without case. Nothing ambiguous is listed: a
// single "k" or "v" can be a letter in a name, and a line read wrongly is
// worse than a line read as written. The crude ones are said in their
// common softened form ("lìn", "đù má"), which is how they are spoken.
var spokenAbbreviations = map[string]string{
	// The crude voice's.
	"vl":   "vãi lìn",
	"vcl":  "vãi cả lìn",
	"vkl":  "vãi cả lìn",
	"vcc":  "vãi cả chưởng",
	"đm":   "đù má",
	"dm":   "đù má",
	"đmm":  "đù má mày",
	"dmm":  "đù má mày",
	"cmn":  "con mẹ nó",
	"clgt": "cái lìn gì thế",
	"vđ":   "vãi đái",
	// Everyday chat shorthand.
	"ko":  "không",
	"k0":  "không",
	"kh":  "không",
	"hok": "không",
	"đc":  "được",
	"dc":  "được",
	"j":   "gì",
	"ntn": "như thế nào",
	"mn":  "mọi người",
	"bt":  "bình thường",
	"đt":  "điện thoại",
}

// spokenForm is a line as it is to be said: every whole-word abbreviation in
// spokenAbbreviations replaced by its words, everything else untouched. A
// line with nothing to replace comes back as it was, byte for byte, which is
// what keeps the clips already made for it (see ttsKey).
func spokenForm(text string) string {
	var out strings.Builder
	changed := false
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	runes := []rune(text)
	for i := 0; i < len(runes); {
		if !word(runes[i]) {
			out.WriteRune(runes[i])
			i++
			continue
		}
		j := i
		for j < len(runes) && word(runes[j]) {
			j++
		}
		w := string(runes[i:j])
		if said, ok := spokenAbbreviations[strings.ToLower(w)]; ok {
			out.WriteString(said)
			changed = true
		} else {
			out.WriteString(w)
		}
		i = j
	}
	if !changed {
		return text
	}
	return out.String()
}
