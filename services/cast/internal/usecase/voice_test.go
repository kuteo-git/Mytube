package usecase

import (
	"context"
	"testing"

	"github.com/lucnguyen/local-youtube/services/cast/internal/domain"
)

// The speaker reads in the voice of the phone that started the cast, and
// follows that phone's changes.

func TestTheSpeakerReadsInTheCastersVoice(t *testing.T) {
	r := newRig()
	r.narrator.set("a@Mai Anh", domain.NarratedReady)
	_, err := r.engine.StartSession(context.Background(), StartRequest{
		UserID: "u1", DeviceID: "r1", VideoIDs: []string{"a"}, Narration: true, Voice: "Mai Anh",
	})
	if err != nil {
		t.Fatal(err)
	}
	loads := r.driver.ops("load")
	if len(loads) != 1 || !loads[0].narrated || loads[0].voice != "Mai Anh" {
		t.Fatalf("loads = %+v, want the narrated sound in Mai Anh", loads)
	}
	if r.narrator.voices[0] != "Mai Anh" {
		t.Fatalf("the gateway was asked for %q", r.narrator.voices[0])
	}
}

func TestANewVoiceTakesOverOnceItsSoundIsReadyFromWhereTheSongIs(t *testing.T) {
	r := newRig()
	r.narrator.set("a@", domain.NarratedReady)
	s := r.startNarrated(t, "a")
	r.playing("a~narrated", 60)

	if _, err := r.engine.SetVoice(context.Background(), s.ID, "Mai Anh"); err != nil {
		t.Fatal(err)
	}
	if n := len(r.driver.ops("load")); n != 1 {
		t.Fatalf("reloaded before the new voice was ready: %d loads", n)
	}
	r.playing("a~narrated", 62)
	if n := len(r.driver.ops("load")); n != 1 {
		t.Fatalf("the old voice stopped before the new one was ready: %d loads", n)
	}

	r.narrator.set("a@Mai Anh", domain.NarratedReady)
	r.playing("a~narrated", 65)
	loads := r.driver.ops("load")
	if len(loads) != 2 || !loads[1].narrated || loads[1].voice != "Mai Anh" || loads[1].arg != 65 {
		t.Fatalf("loads = %+v, want a narrated reload in Mai Anh at 65", loads)
	}
	r.playing("a~narrated", 66)
	if n := len(r.driver.ops("load")); n != 2 {
		t.Fatalf("reloaded again in the voice already playing: %d loads", n)
	}
}

func TestAVoiceChangeWithNarrationOffLoadsNothing(t *testing.T) {
	r := newRig()
	s := r.start(t, "a")
	r.playing("a", 30)
	got, err := r.engine.SetVoice(context.Background(), s.ID, "Mai Anh")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(r.driver.ops("load")); n != 1 || got.Voice != "Mai Anh" {
		t.Fatalf("loads = %d voice = %q", n, got.Voice)
	}
}
