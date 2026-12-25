package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The reported fault: the agent's "12:10" is a moment of a video, and the
// synthesiser read it as ten past twelve.
func TestAMomentInAnAnswerIsSaidInMinutesAndSeconds(t *testing.T) {
	cases := map[string]string{
		"Đoạn đó ở 12:10 nha bạn.":        "Đoạn đó ở 12 phút 10 giây nha bạn.",
		"Lúc 12:05, Hải quay lại.":        "Lúc 12 phút 5 giây, Hải quay lại.",
		"Căng nhất ở 1:02:03.":            "Căng nhất ở 1 giờ 2 phút 3 giây.",
		"Bạn đang ở khoảng 0:45":          "Bạn đang ở khoảng 45 giây",
		"đoạn từ 14:00 đến 15:30":         "đoạn từ 14 phút đến 15 phút 30 giây",
		"ở 1:00:00":                       "ở 1 giờ",
		"mở đầu 0:00":                     "mở đầu 0 giây",
		"dài 75:30.":                      "dài 75 phút 30 giây.",
		"12:10":                           "12 phút 10 giây",
		"đoạn 6:10 phút":                  "đoạn 6 phút 10 giây",
		"12:10 tôi thấy hay":              "12 phút 10 giây tôi thấy hay",
		"[cười] Xem 3:07, 4:08 đi":        "[cười] Xem 3 phút 7 giây, 4 phút 8 giây đi",
		"Đoạn ngày cưới ở 12:10":          "Đoạn ngày cưới ở 12 phút 10 giây",
		"Bây giờ là 15:30 nha bạn.":       "Bây giờ là 15:30 nha bạn.",
		"Mới 9:20 tối thôi":               "Mới 9:20 tối thôi",
		"chiếu lúc 20:00 ngày mai":        "chiếu lúc 20:00 ngày mai",
		"Giờ là 13:30 rồi đó":             "Giờ là 13:30 rồi đó",
		"hiện tại là 8:05":                "hiện tại là 8:05",
		"màn hình 16:9":                   "màn hình 16:9",
		"bản 1.12:10 và 12:75":            "bản 1.12:10 và 12:75",
		"cúp điện từ 8:00 đến 11:30 sáng": "cúp điện từ 8:00 đến 11:30 sáng",
		"Lịch sắp tới là ngày 21 và 22/12/2026, từ 7:30 đến 16:30, để thí nghiệm.": "Lịch sắp tới là ngày 21 và 22/12/2026, từ 7:30 đến 16:30, để thí nghiệm.",
		"Chiều nay mưa từ 14:00 đến 16:00.":                                        "Chiều nay mưa từ 14:00 đến 16:00.",
		"Trận đấu bắt đầu lúc 19:00.":                                              "Trận đấu bắt đầu lúc 19:00.",
		"Trời đang mưa. Bạn đang ở 1:03 nha.":                                      "Trời đang mưa. Bạn đang ở 1 phút 3 giây nha.",
		"Đoạn trời mưa ở 12:10 hay lắm.":                                           "Đoạn trời mưa ở 12 phút 10 giây hay lắm.",
		"Bạn đang ở 1:03, phần sau tiếp tục trận đấu.":                             "Bạn đang ở 1 phút 3 giây, phần sau tiếp tục trận đấu.",
		"Không có mốc nào":                                                         "Không có mốc nào",
	}
	for in, want := range cases {
		if got := spokenMoments(in); got != want {
			t.Errorf("spokenMoments(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// A line of a video is its subtitles', where 219 of the household's lines
// with a "8:28" mean the hour; and its clip is kept under its words.
func TestOnlyAnAnswersMomentsAreSpoken(t *testing.T) {
	var said []string
	speech := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		said = append(said, body.Input)
		_, _ = w.Write([]byte("RIFF" + strings.Repeat("0", 100)))
	}))
	defer speech.Close()
	g := &Gateway{logger: discardLogger(), configDir: t.TempDir(), mediaRoot: t.TempDir(), streamClient: &http.Client{}}
	if err := os.WriteFile(g.ttsConfigPath(), []byte(`{"baseUrl":"`+speech.URL+`/v1","model":"m","voice":"v"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, body := range []string{
		`{"text":"Đoạn hay ở 12:10","stream":true}`,
		`{"text":"Đoạn hay ở 12:10"}`,
		`{"text":"Gọi lúc 12:10","videoId":"abc"}`,
	} {
		w := httptest.NewRecorder()
		g.handleTTS(w, httptest.NewRequest(http.MethodPost, "/api/tts", strings.NewReader(body)))
		if w.Code != http.StatusOK {
			msg, _ := io.ReadAll(w.Body)
			t.Fatalf("%s: %d %s", body, w.Code, msg)
		}
	}
	want := []string{"Đoạn hay ở 12 phút 10 giây", "Đoạn hay ở 12 phút 10 giây", "Gọi lúc 12:10"}
	if strings.Join(said, "|") != strings.Join(want, "|") {
		t.Fatalf("the synthesiser was sent %q", said)
	}
}
