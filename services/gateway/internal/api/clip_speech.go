package api

import (
	"context"
	"net/http"
	"time"

	"github.com/lucnguyen/local-youtube/internal/mediaroot"
)

const (
	// A clip is left after nine seconds in the middle (52 watches, 2026-12-29),
	// so most of what lies beyond would be made for nobody.
	clipSpeechAhead = 15
	// By then whoever it was for has swiped to the clip or past it.
	clipSpeechWithin = time.Minute
)

// handlePrepareClipSpeech makes the first of a clip's narration before anybody
// swipes to it, so that the pass started there finds it on disk. Behind every
// line somebody is waiting for, and only of lines translated already: asking a
// model for a clip that may never be seen is what the sweep is for.
func (g *Gateway) handlePrepareClipSpeech(w http.ResponseWriter, r *http.Request) {
	id := mediaroot.ClipFolder(r.PathValue("id"))
	style, known := requestedStyle(r)
	if _, is := mediaroot.ClipID(id); !is || !known {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no such clip or style"})
		return
	}
	if style == "" {
		style = styleDraft
	}
	voice := g.requestedVoice(r)
	w.WriteHeader(http.StatusAccepted)
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), clipSpeechWithin)
		defer cancel()
		g.prepareClipSpeech(ctx, id, style, voice)
	}()
}

func (g *Gateway) prepareClipSpeech(ctx context.Context, id string, style translationStyle, voice string) {
	cues, translate, err := g.narrationCues(id)
	if err != nil || !translate {
		return
	}
	lines, owned := styleTranslations(g.mediaRoot, id, loadTranslateConfig(g.translateConfigPath()).Model, style, cues)
	for i, cue := range cues {
		if cue.Start >= clipSpeechAhead || ctx.Err() != nil {
			return
		}
		if owned[cue.Text] {
			g.spokenClip(ctx, id, lines[cue.Text], slotFor(cues, i), voice, false)
		}
	}
}
