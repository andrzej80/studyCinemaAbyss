package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// upstreamHeader показывает, какой сервис обработал запрос.
const upstreamHeader = "X-Upstream"

type Config struct {
	Port                   string
	MonolithURL            *url.URL
	MoviesServiceURL       *url.URL
	EventsServiceURL       *url.URL
	GradualMigration       bool
	MoviesMigrationPercent int
}

type Gateway struct {
	monolith *httputil.ReverseProxy
	movies   *httputil.ReverseProxy
	events   *httputil.ReverseProxy

	gradualMigration bool
	moviesPercent    int
	roll             func() int
}

func NewGateway(cfg Config) *Gateway {
	return &Gateway{
		monolith:         newUpstream("monolith", cfg.MonolithURL),
		movies:           newUpstream("movies-service", cfg.MoviesServiceURL),
		events:           newUpstream("events-service", cfg.EventsServiceURL),
		gradualMigration: cfg.GradualMigration,
		moviesPercent:    cfg.MoviesMigrationPercent,
		roll:             func() int { return rand.IntN(100) },
	}
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch path := r.URL.Path; {
	case path == "/health":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprint(w, "Proxy is healthy")
	case path == "/api/movies/health":
		// Этого маршрута нет в монолите, поэтому процент миграции к нему не применяется.
		g.movies.ServeHTTP(w, r)
	case hasPrefix(path, "/api/movies"):
		if g.useMicroservice(g.moviesPercent) {
			g.movies.ServeHTTP(w, r)
		} else {
			g.monolith.ServeHTTP(w, r)
		}
	case hasPrefix(path, "/api/events"):
		g.events.ServeHTTP(w, r)
	default:
		// Домены, которые ещё не вынесены, обслуживает монолит.
		g.monolith.ServeHTTP(w, r)
	}
}

func (g *Gateway) useMicroservice(percent int) bool {
	if !g.gradualMigration {
		return true
	}
	return g.roll() < percent
}

func hasPrefix(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func newUpstream(name string, target *url.URL) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.SetXForwarded()
		},
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Set(upstreamHeader, name)
			log.Printf("%s %s -> %s %d", resp.Request.Method, resp.Request.URL.Path, name, resp.StatusCode)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("%s %s -> %s failed: %v", r.Method, r.URL.Path, name, err)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set(upstreamHeader, name)
			w.WriteHeader(http.StatusBadGateway)
			json.NewEncoder(w).Encode(map[string]string{"error": name + " is unavailable"})
		},
	}
}

func loadConfig() (Config, error) {
	cfg := Config{Port: getEnv("PORT", "8000")}

	for _, u := range []struct {
		key, fallback string
		dst           **url.URL
	}{
		{"MONOLITH_URL", "http://localhost:8080", &cfg.MonolithURL},
		{"MOVIES_SERVICE_URL", "http://localhost:8081", &cfg.MoviesServiceURL},
		{"EVENTS_SERVICE_URL", "http://localhost:8082", &cfg.EventsServiceURL},
	} {
		parsed, err := url.Parse(getEnv(u.key, u.fallback))
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return cfg, fmt.Errorf("%s must be an absolute URL, got %q", u.key, os.Getenv(u.key))
		}
		*u.dst = parsed
	}

	var err error
	if cfg.GradualMigration, err = strconv.ParseBool(getEnv("GRADUAL_MIGRATION", "true")); err != nil {
		return cfg, fmt.Errorf("GRADUAL_MIGRATION must be true or false: %w", err)
	}
	cfg.MoviesMigrationPercent, err = strconv.Atoi(getEnv("MOVIES_MIGRATION_PERCENT", "0"))
	if err != nil || cfg.MoviesMigrationPercent < 0 || cfg.MoviesMigrationPercent > 100 {
		return cfg, fmt.Errorf("MOVIES_MIGRATION_PERCENT must be an integer from 0 to 100, got %q", os.Getenv("MOVIES_MIGRATION_PERCENT"))
	}
	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("Starting proxy on port %s: gradual_migration=%t, movies_migration_percent=%d",
		cfg.Port, cfg.GradualMigration, cfg.MoviesMigrationPercent)

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           NewGateway(cfg),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Fatal(server.ListenAndServe())
}
