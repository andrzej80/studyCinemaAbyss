package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func newTestGateway(t *testing.T, gradual bool, percent int) *Gateway {
	t.Helper()
	upstream := func(name string) *url.URL {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			io.WriteString(w, name+" "+r.Method+" "+r.URL.RequestURI()+" "+string(body))
		}))
		t.Cleanup(s.Close)
		u, _ := url.Parse(s.URL)
		return u
	}
	return NewGateway(Config{
		MonolithURL:            upstream("monolith"),
		MoviesServiceURL:       upstream("movies"),
		EventsServiceURL:       upstream("events"),
		GradualMigration:       gradual,
		MoviesMigrationPercent: percent,
	})
}

func do(g *Gateway, method, target, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	g.ServeHTTP(w, httptest.NewRequest(method, target, strings.NewReader(body)))
	return w
}

func TestRouting(t *testing.T) {
	g := newTestGateway(t, true, 0)
	for target, want := range map[string]string{
		"/api/users?id=1":    "monolith GET /api/users?id=1 ",
		"/api/payments":      "monolith GET /api/payments ",
		"/api/subscriptions": "monolith GET /api/subscriptions ",
		"/api/movies?id=7":   "monolith GET /api/movies?id=7 ",
		"/api/movies-old":    "monolith GET /api/movies-old ",
		"/api/movies/health": "movies GET /api/movies/health ",
		"/api/events/health": "events GET /api/events/health ",
	} {
		if got := do(g, "GET", target, "").Body.String(); got != want {
			t.Errorf("%s: got %q, want %q", target, got, want)
		}
	}
	if got := do(g, "POST", "/api/events/movie", "{}").Body.String(); got != "events POST /api/events/movie {}" {
		t.Errorf("POST body is not forwarded: %q", got)
	}
}

func TestHealth(t *testing.T) {
	w := do(newTestGateway(t, true, 50), "GET", "/health", "")
	if w.Code != 200 || w.Body.String() != "Proxy is healthy" {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
}

func TestMoviesMigration(t *testing.T) {
	for _, tc := range []struct {
		name       string
		gradual    bool
		percent    int
		wantMovies int // из 100 запросов
	}{
		{"0 percent", true, 0, 0},
		{"30 percent", true, 30, 30},
		{"100 percent", true, 100, 100},
		{"flag off sends everything to the microservice", false, 0, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newTestGateway(t, tc.gradual, tc.percent)
			next := 0
			g.roll = func() int { next++; return next - 1 } // 0..99 по одному разу
			got := 0
			for range 100 {
				if do(g, "GET", "/api/movies", "").Header().Get(upstreamHeader) == "movies-service" {
					got++
				}
			}
			if got != tc.wantMovies {
				t.Fatalf("movies-service got %d requests, want %d", got, tc.wantMovies)
			}
		})
	}
}

func TestUnavailableUpstream(t *testing.T) {
	g := newTestGateway(t, true, 0)
	dead, _ := url.Parse("http://127.0.0.1:1")
	g.monolith = newUpstream("monolith", dead)
	w := do(g, "GET", "/api/users", "")
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "monolith is unavailable") {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
}

func TestLoadConfigRejectsBadPercent(t *testing.T) {
	for _, v := range []string{"-1", "101", "half"} {
		t.Setenv("MOVIES_MIGRATION_PERCENT", v)
		if _, err := loadConfig(); err == nil {
			t.Errorf("%q must be rejected", v)
		}
	}
}
