package youtube

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOnlyANotFoundSaysTheVideoIsGone(t *testing.T) {
	cases := []struct {
		status     int
		exists, ok bool
	}{
		{http.StatusOK, true, true},
		{http.StatusNotFound, false, true},
		{http.StatusBadRequest, false, false},
		{http.StatusUnauthorized, false, false},
		{http.StatusForbidden, false, false},
		{http.StatusTooManyRequests, false, false},
		{http.StatusBadGateway, false, false},
	}
	for _, c := range cases {
		var asked string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked = r.URL.Query().Get("url")
			w.WriteHeader(c.status)
		}))
		checker := NewExistenceChecker(5 * time.Second)
		checker.baseURL = server.URL

		exists, err := checker.Exists(context.Background(), "4anPwPCP-WQ")
		server.Close()

		if exists != c.exists || (err == nil) != c.ok {
			t.Errorf("status %d: exists=%v err=%v, want exists=%v answered=%v", c.status, exists, err, c.exists, c.ok)
		}
		if asked != "https://www.youtube.com/watch?v=4anPwPCP-WQ" {
			t.Errorf("asked about %q", asked)
		}
	}
}
