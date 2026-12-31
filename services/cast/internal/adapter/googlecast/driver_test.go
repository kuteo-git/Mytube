package googlecast

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lucnguyen/local-youtube/services/cast/internal/adapter/lan"
	"github.com/lucnguyen/local-youtube/services/cast/internal/domain"
)

type seen struct {
	method, path string
	body         map[string]any
}

func bridge(t *testing.T, answers map[string]string) (*Driver, *[]seen) {
	t.Helper()
	var calls []seen
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		calls = append(calls, seen{r.Method, r.URL.Path, body})
		if a, ok := answers[r.URL.Path]; ok {
			_, _ = w.Write([]byte(a))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, lan.MediaBase("http://10.0.0.2:8180"), time.Second), &calls
}

func TestATelevisionIsNotASpeaker(t *testing.T) {
	d, _ := bridge(t, map[string]string{"/devices": `[
		{"uuid":"u1","name":"Nest Mini","model":"Google Nest Mini","cast_type":"audio"},
		{"uuid":"u2","name":"Cả nhà","model":"Google Cast Group","cast_type":"group"},
		{"uuid":"u3","name":"TV","model":"Chromecast","cast_type":"cast"}]`})
	devices, err := d.Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(devices) != 2 || devices[0].ID != "u1" || devices[1].ID != "u2" || !devices[0].Online {
		t.Fatalf("devices = %+v", devices)
	}
}

func TestLoadHandsTheSpeakerTheAudioURL(t *testing.T) {
	d, calls := bridge(t, nil)
	key, err := d.Load(context.Background(), "u1", "s1",
		domain.Item{VideoID: "abc", Title: "Bài", ThumbnailURL: "https://i.ytimg.com/a.jpg"}, 90, true, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if key != "http://10.0.0.2:8180/api/videos/abc/audio" {
		t.Fatalf("key = %q", key)
	}
	c := (*calls)[0]
	if c.method != http.MethodPost || c.path != "/devices/u1/load" || c.body["url"] != key ||
		c.body["content_type"] != "audio/mp4" || c.body["start_s"] != float64(90) || c.body["thumbnail"] != "https://i.ytimg.com/a.jpg" {
		t.Fatalf("call = %+v", c)
	}
}

func TestVolumeIsAFraction(t *testing.T) {
	d, calls := bridge(t, nil)
	_ = d.SetVolume(context.Background(), "u1", 40)
	if (*calls)[0].body["level"] != 0.4 {
		t.Fatalf("body = %+v", (*calls)[0].body)
	}
}

func TestStatusOf(t *testing.T) {
	cases := []struct {
		name string
		in   bridgeStatus
		want domain.DeviceStatus
	}{
		{"our song playing",
			bridgeStatus{PlayerState: "PLAYING", AppID: defaultReceiver, ContentID: "http://m/a", CurrentTime: 12.7, Duration: 244.6, VolumeLevel: 0.3},
			domain.DeviceStatus{State: domain.DevicePlaying, MediaKey: "http://m/a", PositionS: 12, DurationS: 245, Volume: 30}},
		{"finished",
			bridgeStatus{PlayerState: "IDLE", AppID: defaultReceiver, ContentID: "http://m/a", IdleReason: "FINISHED"},
			domain.DeviceStatus{State: domain.DeviceIdle, MediaKey: "http://m/a", IdleReason: domain.IdleFinished}},
		{"another app",
			bridgeStatus{PlayerState: "PLAYING", AppID: "CC32E753"},
			domain.DeviceStatus{State: domain.DevicePlaying, MediaKey: "app:CC32E753"}},
		{"nothing running",
			bridgeStatus{PlayerState: "UNKNOWN"},
			domain.DeviceStatus{State: domain.DeviceIdle}},
		{"buffering",
			bridgeStatus{PlayerState: "BUFFERING", AppID: defaultReceiver, ContentID: "http://m/a"},
			domain.DeviceStatus{State: domain.DeviceLoading, MediaKey: "http://m/a"}},
	}
	for _, c := range cases {
		if got := statusOf(c.in); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestABridgeThatIsDownIsAnError(t *testing.T) {
	d := New("http://127.0.0.1:1", lan.MediaBase("http://x"), 200*time.Millisecond)
	if _, err := d.Devices(context.Background()); err == nil {
		t.Fatal("no error from a bridge that is not there")
	}
}

func TestTheNarratedSoundHasItsOwnAddress(t *testing.T) {
	d, calls := bridge(t, nil)
	key, err := d.Load(context.Background(), "u1", "s1", domain.Item{VideoID: "abc"}, 47, false, true, "")
	if err != nil {
		t.Fatal(err)
	}
	const want = "http://10.0.0.2:8180/api/videos/abc/audio/narrated.wav"
	if key != want || (*calls)[0].body["url"] != want || (*calls)[0].body["content_type"] != "audio/wav" {
		t.Fatalf("key = %q, body = %v", key, (*calls)[0].body)
	}
}

func TestTheNarratedSoundIsReadInTheCastersVoice(t *testing.T) {
	d, calls := bridge(t, nil)
	key, err := d.Load(context.Background(), "u1", "s1", domain.Item{VideoID: "abc"}, 47, false, true, "Mai Anh")
	if err != nil {
		t.Fatal(err)
	}
	const want = "http://10.0.0.2:8180/api/videos/abc/audio/narrated.wav?voice=Mai+Anh"
	if key != want || (*calls)[0].body["url"] != want {
		t.Fatalf("key = %q, body = %v", key, (*calls)[0].body)
	}
}

// The Mac's address is DHCP's, and one read at the start sent every song to an
// address it no longer had.
func TestEachSongIsFetchedFromTheAddressOfTheMoment(t *testing.T) {
	d, calls := bridge(t, nil)
	address := "http://169.254.21.144:8180"
	d.mediaBase = func() (string, error) { return address, nil }
	item := domain.Item{VideoID: "abc", ThumbnailURL: "/media/abc/thumb.jpg"}
	for _, address = range []string{"http://169.254.21.144:8180", "http://10.25.113.151:8180", "http://10.25.113.77:8180"} {
		if _, err := d.Load(context.Background(), "u1", "s1", item, 0, true, false, ""); err != nil {
			t.Fatal(err)
		}
		sent := (*calls)[len(*calls)-1].body
		if sent["url"] != address+"/api/videos/abc/audio" || sent["thumbnail"] != address+"/media/abc/thumb.jpg" {
			t.Errorf("at %s the speaker was sent %v", address, sent)
		}
	}
}

func TestWithNoAddressNothingIsSent(t *testing.T) {
	d, calls := bridge(t, nil)
	d.mediaBase = func() (string, error) { return "", lan.ErrNoAddress }
	if _, err := d.Load(context.Background(), "u1", "s1", domain.Item{VideoID: "abc"}, 0, true, false, ""); !errors.Is(err, lan.ErrNoAddress) {
		t.Fatalf("err = %v, want ErrNoAddress", err)
	}
	if len(*calls) != 0 {
		t.Fatal("the speaker was sent a song it has nowhere to fetch from")
	}
}
