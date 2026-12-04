// Package captureapi is a thin authenticated proxy in front of the GitHub
// Contents API, scoped to a single repository. The capture PWA talks to it
// instead of GitHub so the GitHub token lives server-side (a Fly secret)
// and the phone only holds an app token.
package captureapi

import (
	"crypto/subtle"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
)

type Config struct {
	// AppToken is the bearer token the PWA must present.
	AppToken string
	// GitHubToken authenticates the upstream call to api.github.com.
	GitHubToken string
	// Owner/Repo pin which repository may be touched. Requests for any
	// other repository are rejected.
	Owner string
	Repo  string
	// AllowedOrigins are echoed for CORS. Exact match per origin.
	AllowedOrigins []string
	// Upstream overrides the GitHub API base URL in tests.
	Upstream string
	// Client is the HTTP client for upstream calls; http.DefaultClient if nil.
	Client *http.Client
	// Agent, when set, is mounted at /agent behind the same app-token check.
	Agent http.Handler
	// Auth, when set, mounts the Google sign-in flow at /auth/*.
	Auth http.Handler
	// Session, when set, reports whether a request carries a valid signed-in
	// session. A request is authorized by either a session or the app token,
	// so the phone can drop its token the moment sign-in works.
	Session func(*http.Request) (string, bool)
	// Rate limits; zero uses safe defaults. Refill is tokens per minute.
	AgentBurst        int
	AgentRefillPerMin float64
	WriteBurst        int
	WriteRefillPerMin float64
}

func (c Config) upstream() string {
	if c.Upstream != "" {
		return strings.TrimSuffix(c.Upstream, "/")
	}
	return "https://api.github.com"
}

func (c Config) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return http.DefaultClient
}

func NewHandler(cfg Config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	if cfg.Auth != nil {
		mux.Handle("/auth/", cfg.Auth)
	}
	writeLimiter := newRateLimiter(orInt(cfg.WriteBurst, 30), orFloat(cfg.WriteRefillPerMin, 60), nil)
	mux.Handle("/repos/", proxyHandler(cfg, writeLimiter))
	if cfg.Agent != nil {
		// Auth first, then the per-endpoint budget: unauthenticated callers
		// cannot drain the bucket, and a leaked token still hits the ceiling.
		agentLimiter := newRateLimiter(orInt(cfg.AgentBurst, 15), orFloat(cfg.AgentRefillPerMin, 30), nil)
		mux.Handle("/agent", requireAppToken(cfg, rateLimited(agentLimiter, cfg.Agent)))
	}
	return withCORS(cfg, mux)
}

func requireAppToken(cfg Config, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !authorized(cfg, r) {
			logRejected(r)
			http.Error(w, `{"message":"bad app token"}`, http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func withCORS(cfg Config, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		for _, allowed := range cfg.AllowedOrigins {
			if origin == allowed {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				// The session cookie is the point of sign-in, and a browser
				// only sends it cross-origin when this is set.
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				// POST is /agent; without it the browser preflight fails.
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept, X-GitHub-Api-Version")
				w.Header().Set("Access-Control-Max-Age", "86400")
				break
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// Check before ServeMux, which would otherwise redirect ".." paths.
		if strings.Contains(r.URL.Path, "..") {
			http.Error(w, `{"message":"path not allowed"}`, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func proxyHandler(cfg Config, writeLimiter *rateLimiter) http.Handler {
	prefix := fmt.Sprintf("/repos/%s/%s/contents/", cfg.Owner, cfg.Repo)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !authorized(cfg, r) {
			http.Error(w, `{"message":"bad app token"}`, http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodPut, http.MethodDelete:
		default:
			http.Error(w, `{"message":"method not allowed"}`, http.StatusMethodNotAllowed)
			return
		}
		// Reject anything outside the pinned repo's contents endpoint,
		// including path traversal that would escape it after cleaning.
		if !strings.HasPrefix(r.URL.Path, prefix) || strings.Contains(r.URL.Path, "..") {
			http.Error(w, `{"message":"path not allowed"}`, http.StatusForbidden)
			return
		}
		// Reads are cheap and the PWA does many (stale-while-revalidate); only
		// bound mutations so a leaked token cannot hammer the repo with writes.
		if (r.Method == http.MethodPut || r.Method == http.MethodDelete) && !writeLimiter.allow() {
			w.Header().Set("Retry-After", "2")
			http.Error(w, `{"message":"rate limit exceeded, slow down"}`, http.StatusTooManyRequests)
			return
		}

		up, err := http.NewRequestWithContext(r.Context(), r.Method,
			cfg.upstream()+r.URL.Path+"?"+r.URL.RawQuery, r.Body)
		if err != nil {
			http.Error(w, `{"message":"bad request"}`, http.StatusBadRequest)
			return
		}
		up.Header.Set("Authorization", "Bearer "+cfg.GitHubToken)
		up.Header.Set("Accept", "application/vnd.github+json")
		up.Header.Set("X-GitHub-Api-Version", "2022-11-28")

		res, err := cfg.client().Do(up)
		if err != nil {
			http.Error(w, `{"message":"upstream unreachable"}`, http.StatusBadGateway)
			return
		}
		defer res.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(res.StatusCode)
		io.Copy(w, res.Body)
	})
}

func authorized(cfg Config, r *http.Request) bool {
	if cfg.Session != nil {
		if _, ok := cfg.Session(r); ok {
			return true
		}
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || cfg.AppToken == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(normalizeToken(token)), []byte(normalizeToken(cfg.AppToken))) == 1
}

// logRejected records the shape of a rejected token, never the token: its
// length and whether it looks like a GitHub token, which tells a typo apart
// from an app that is still sending its old GitHub key.
func logRejected(r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	kind := "app-shaped"
	switch {
	case !ok:
		kind = "no bearer header"
	case strings.HasPrefix(token, "github_pat_") || strings.HasPrefix(token, "ghp_"):
		kind = "a GitHub token"
	}
	log.Printf("auth: rejected %s %s: %s, %d chars after cleanup", r.Method, r.URL.Path, kind, len(normalizeToken(token)))
}

// normalizeToken forgives what a phone keyboard does to a typed token: a
// capital first letter, stray spaces, and a dash swapped for a look-alike
// dash. Only ASCII letters and digits count, lowercased. App tokens carry
// their strength in those characters; the dashes are only for reading.
func normalizeToken(t string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(t) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
