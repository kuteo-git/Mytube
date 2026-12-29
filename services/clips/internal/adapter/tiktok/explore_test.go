package tiktok

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lucnguyen/local-youtube/services/clips/internal/domain"
)

// As tiktok.com sent it on 2026-12-28, cut to the fields that are read.
const answer = `{"itemList": [
	{"id": "7700000000000000001", "desc": "hát #amnhac", "createTime": 1797900000,
	 "author": {"uniqueId": "ca.si", "nickname": "Ca Sĩ"},
	 "stats": {"collectCount": 5, "commentCount": 2, "diggCount": 100, "playCount": 9000, "shareCount": 3},
	 "video": {"duration": 31, "width": 576, "height": 1024}},
	{"id": "7700000000000000002", "desc": "mua đi", "createTime": 1797900000, "isAd": true,
	 "author": {"uniqueId": "shop", "nickname": "Shop"}, "stats": {}, "video": {"duration": 20}},
	{"id": "7700000000000000003", "desc": "ảnh", "createTime": 1797900000, "imagePost": {"images": []},
	 "author": {"uniqueId": "anh", "nickname": "Ảnh"}, "stats": {}, "video": {}}
]}`

func TestTheExplorePageIsReadWithItsCookies(t *testing.T) {
	tabsAsked := map[string]bool{}
	tt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/explore" {
			http.SetCookie(w, &http.Cookie{Name: "ttwid", Value: "1"})
			return
		}
		if _, err := r.Cookie("ttwid"); err != nil {
			t.Error("asked without the cookies of the page")
		}
		tab := r.URL.Query().Get("categoryType")
		tabsAsked[tab] = true
		if tab == "103" {
			return // what a refusal looks like: 200 and nothing
		}
		_, _ = fmt.Fprint(w, answer)
	}))
	defer tt.Close()
	e := &Explorer{base: tt.URL + "/", proxy: func() string { t.Error("Vietnam was asked for through the proxy"); return "" }, pause: 0}

	found, bytes, err := e.Explore(context.Background(), domain.VN, 0)
	if err == nil || !strings.Contains(err.Error(), "tab 103") {
		t.Fatalf("the refused tab is not told of: %v", err)
	}
	if len(tabsAsked) != 21 || len(found) != 20*3 || bytes != 0 {
		t.Fatalf("%d tabs, %d clips, %d bytes of the proxy", len(tabsAsked), len(found), bytes)
	}
	one := found[0]
	if one.ID != "7700000000000000001" || one.Handle != "ca.si" || one.ChannelName != "Ca Sĩ" || one.Genre != domain.Music ||
		one.Region != domain.VN || one.DurationS != 31 || one.Likes != 100 || one.Plays != 9000 || one.Saves != 5 || one.Shares != 3 ||
		one.PublishedAt.Unix() != 1797900000 {
		t.Fatalf("%+v", one)
	}
	if !one.Wanted() || found[1].Wanted() || found[2].Wanted() {
		t.Fatal("the advertisement and the slide show are to be left out, and only they")
	}
}

func TestATabThatListsNothingIsAskedForAgain(t *testing.T) {
	asked := map[string]int{}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "item_list") {
			return
		}
		tab := r.URL.Query().Get("categoryType")
		if asked[tab]++; asked[tab] == 1 || tab == "118" {
			_, _ = fmt.Fprint(w, `{"itemList": []}`)
			return
		}
		_, _ = fmt.Fprint(w, answer)
	}))
	defer proxy.Close()
	e := &Explorer{base: "http://tiktok.test/", proxy: func() string { return proxy.URL }}
	found, _, err := e.Explore(context.Background(), domain.JP, 1<<20)
	if len(found) != 7*3 {
		t.Fatalf("%d clips, want those of every tab but the one that never answers", len(found))
	}
	if err == nil || !strings.Contains(err.Error(), "tab 118") {
		t.Fatalf("the tab that never answers is not told of: %v", err)
	}
}

func TestAmericaIsAskedThroughTheProxyAndPaidFor(t *testing.T) {
	var user string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user = r.Header.Get("Proxy-Authorization")
		if strings.Contains(r.URL.Path, "item_list") {
			_, _ = fmt.Fprint(w, answer)
		}
	}))
	defer proxy.Close()
	through := strings.Replace(proxy.URL, "http://", "http://me:secret@", 1)
	e := &Explorer{base: "http://tiktok.test/", proxy: func() string { return through }}
	found, bytes, err := e.Explore(context.Background(), domain.US, 1<<20)
	if err != nil || len(found) != 11*3 || found[0].Region != domain.US {
		t.Fatalf("%d clips, %v", len(found), err)
	}
	if bytes < int64(11*len(answer)) {
		t.Fatalf("%d bytes counted", bytes)
	}
	if few, _, err := e.Explore(context.Background(), domain.US, 1); len(few) != 3 || !errors.Is(err, errSpent) {
		t.Fatalf("read on for %d clips with its share spent, %v", len(few), err)
	}
	// me__cr.us:secret
	if user != "Basic bWVfX2NyLnVzOnNlY3JldA==" {
		t.Fatalf("asked as %s", user)
	}
}

func TestKoreaIsAskedForAsKorea(t *testing.T) {
	var user, asked string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "item_list") {
			user, asked = r.Header.Get("Proxy-Authorization"), r.URL.RawQuery
			_, _ = fmt.Fprint(w, answer)
		}
	}))
	defer proxy.Close()
	through := strings.Replace(proxy.URL, "http://", "http://me:secret@", 1)
	e := &Explorer{base: "http://tiktok.test/", proxy: func() string { return through }}
	found, _, err := e.Explore(context.Background(), domain.KR, 1<<20)
	if err != nil || len(found) != 5*3 || found[0].Region != domain.KR {
		t.Fatalf("%d clips, %v", len(found), err)
	}
	// me__cr.kr:secret
	if user != "Basic bWVfX2NyLmtyOnNlY3JldA==" || !strings.Contains(asked, "browser_language=ko-KR") || !strings.Contains(asked, "region=KR") {
		t.Fatalf("asked as %s for %s", user, asked)
	}
}

func TestEveryRegionHasItsPlace(t *testing.T) {
	for _, region := range domain.Regions {
		if len(places[region].tabs) == 0 {
			t.Errorf("%s has no tabs", region)
		}
	}
}

func TestNoProxyIsNoAmericaAndNoErrorShowsItsPassword(t *testing.T) {
	e := New(func() string { return "" })
	if _, _, err := e.Explore(context.Background(), domain.US, 1<<20); err != ErrNoProxy {
		t.Fatal(err)
	}
	for _, bad := range []string{"http://me:hunter2@127.0.0.1:1", "http://me:hunter2@bad host"} {
		e.proxy = func() string { return bad }
		_, _, err := e.Explore(context.Background(), domain.US, 1<<20)
		if err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Fatalf("%v", err)
		}
	}
}
