package usecase

import (
	"bufio"
	"html"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/lucnguyen/local-youtube/services/catalog/internal/domain"
)

// A caption file cut into passages for the agent's transcript search.
//
// YouTube's automatic captions roll: each cue repeats the line before it with
// a few words added, so a file read as it is says every sentence two or three
// times. A line already said in the last few cues is dropped, which leaves the
// speech once.

var (
	captionCue = regexp.MustCompile(`^(?:(\d+):)?(\d{1,2}):(\d{2})[.,](\d{1,3})\s+-->`)
	captionTag = regexp.MustCompile(`<[^>]+>`)
)

// CaptionLine is one spoken line and the second it starts at.
type CaptionLine struct {
	Start float64
	Text  string
}

const (
	// ChunkWords and ChunkOverlap: about a minute of speech per passage, with
	// a fifth carried into the next so a sentence cut at the edge is whole in
	// one of the two.
	ChunkWords   = 160
	ChunkOverlap = 32
	// A line is a repeat when it was said in the last this many cues.
	captionRecent = 3
)

// CaptionLines reads a WebVTT file into its spoken lines, repeats removed.
func CaptionLines(r io.Reader) []CaptionLine {
	var (
		out    []CaptionLine
		recent []string
		start  = -1.0
	)
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		raw := scanner.Text()
		if m := captionCue.FindStringSubmatch(raw); m != nil {
			h, _ := strconv.Atoi(m[1])
			mi, _ := strconv.Atoi(m[2])
			s, _ := strconv.Atoi(m[3])
			frac, _ := strconv.ParseFloat("0."+m[4], 64)
			start = float64(h*3600+mi*60+s) + frac
			continue
		}
		// YouTube writes entities in caption text ("&nbsp;", "&gt;&gt;").
		text := strings.TrimSpace(html.UnescapeString(captionTag.ReplaceAllString(raw, "")))
		if start < 0 || text == "" || slices.Contains(recent, text) {
			continue
		}
		out = append(out, CaptionLine{Start: start, Text: text})
		recent = append(recent, text)
		if len(recent) > captionRecent {
			recent = recent[1:]
		}
	}
	return out
}

// Chunks cuts lines into passages of words words, each starting overlap words
// before the last one ended.
func Chunks(lines []CaptionLine, words, overlap int) []domain.TranscriptChunk {
	type word struct {
		at   float64
		text string
	}
	var all []word
	for _, l := range lines {
		for _, w := range strings.Fields(l.Text) {
			all = append(all, word{l.Start, w})
		}
	}
	var out []domain.TranscriptChunk
	for i := 0; i < len(all); i += words - overlap {
		end := min(i+words, len(all))
		texts := make([]string, 0, end-i)
		for _, w := range all[i:end] {
			texts = append(texts, w.text)
		}
		out = append(out, domain.TranscriptChunk{StartSeconds: int(all[i].at), Text: strings.Join(texts, " ")})
		if end == len(all) {
			break
		}
	}
	return out
}
