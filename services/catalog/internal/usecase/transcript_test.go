package usecase

import (
	"strings"
	"testing"
)

// A rolling automatic caption, as yt-dlp writes it: each cue repeats the last.
const rollingVTT = `WEBVTT
Kind: captions
Language: en

00:00:01.120 --> 00:00:03.000 align:start position:0%
so<00:00:01.400><c> today</c><00:00:01.600><c> we</c>

00:00:03.000 --> 00:00:03.010 align:start position:0%
so today we

00:00:03.010 --> 00:00:05.000 align:start position:0%
so today we
are<00:00:03.300><c> going</c><00:00:03.500><c> to</c><00:00:03.700><c> cook</c>

01:02.500 --> 01:04.000
pho with beef
`

func TestARollingCaptionIsReadOnce(t *testing.T) {
	lines := CaptionLines(strings.NewReader(rollingVTT))
	var got []string
	for _, l := range lines {
		got = append(got, l.Text)
	}
	want := []string{"so today we", "are going to cook", "pho with beef"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("lines = %q, want %q", got, want)
	}
	if lines[1].Start != 3.01 || lines[2].Start != 62.5 {
		t.Fatalf("starts = %v %v, want 3.01 and 62.5 (minutes without hours)", lines[1].Start, lines[2].Start)
	}
}

func TestChunksOverlapAndKeepTheirStart(t *testing.T) {
	var lines []CaptionLine
	for i := range 10 {
		lines = append(lines, CaptionLine{Start: float64(i * 10), Text: "a b c d"})
	}
	chunks := Chunks(lines, 16, 4)
	if len(chunks) != 3 {
		t.Fatalf("got %d chunks, want 3 (40 words, 12 new per chunk)", len(chunks))
	}
	if chunks[1].StartSeconds != 30 {
		t.Fatalf("second chunk starts at %d, want 30 (word 12 is in the line at 30s)", chunks[1].StartSeconds)
	}
	if n := len(strings.Fields(chunks[2].Text)); n != 16 {
		t.Fatalf("last chunk has %d words, want 16", n)
	}
}

func TestNoSpeechIsNoChunk(t *testing.T) {
	if got := Chunks(CaptionLines(strings.NewReader("WEBVTT\n\n")), ChunkWords, ChunkOverlap); len(got) != 0 {
		t.Fatalf("got %d chunks from an empty file", len(got))
	}
}

func TestEntitiesInCaptionsAreReadAsText(t *testing.T) {
	lines := CaptionLines(strings.NewReader("WEBVTT\n\n00:00:01.000 --> 00:00:02.000\n&gt;&gt; Oh [&nbsp;__&nbsp;] wow\n"))
	if len(lines) != 1 || lines[0].Text != ">> Oh [\u00a0__\u00a0] wow" {
		t.Fatalf("lines = %+v", lines)
	}
}
