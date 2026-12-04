// personal-api is the Fly.io service behind Merl's organizer PWA: the
// authenticated GitHub proxy for file reads and writes, plus the /agent
// endpoint that runs real-time organizer commands through the Anthropic API.
// It also hosts the Discord assistant (internal/claudia), which needs the
// machine to stay awake: its schedule runs on a ticker, not on requests.
package main

import (
	"cmp"
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"

	"personalwebsite/internal/agent"
	"personalwebsite/internal/auth"
	"personalwebsite/internal/captureapi"
	"personalwebsite/internal/claudia"
	"personalwebsite/internal/discordbot"
	"personalwebsite/internal/lifeorg"
)

func main() {
	cfg := captureapi.Config{
		AppToken:    os.Getenv("APP_TOKEN"),
		GitHubToken: os.Getenv("GITHUB_TOKEN"),
		Owner:       cmp.Or(os.Getenv("REPO_OWNER"), "Merlness"),
		Repo:        cmp.Or(os.Getenv("REPO_NAME"), "life-organizer"),
		AllowedOrigins: strings.Split(
			cmp.Or(os.Getenv("ALLOWED_ORIGINS"), "https://merlmartin.com"), ","),
	}

	var handler http.Handler
	if cfg.AppToken == "" || cfg.GitHubToken == "" {
		// Boot healthy so a fresh deploy does not crash-loop; secrets can be
		// set afterwards (fly secrets set restarts the machine with them).
		log.Print("WARNING: APP_TOKEN and/or GITHUB_TOKEN missing; serving 503s until secrets are set")
		handler = degraded()
	} else {
		cfg.Agent = buildAgent(cfg)
		if a := buildAuth(); a != nil {
			cfg.Auth = a.Handler()
			cfg.Session = a.Current
		}
		handler = captureapi.NewHandler(cfg)
	}

	startAssistant(cfg)

	addr := ":" + cmp.Or(os.Getenv("PORT"), "8080")
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       20 * time.Second,
		IdleTimeout:       120 * time.Second,
		// No WriteTimeout: an /agent reply can legitimately run up to the
		// handler's 55s budget, and a short WriteTimeout would truncate it.
	}
	log.Printf("personal-api listening on %s for %s/%s", addr, cfg.Owner, cfg.Repo)
	log.Fatal(srv.ListenAndServe())
}

func repoClient(cfg captureapi.Config) *lifeorg.Client {
	return &lifeorg.Client{
		Token:  cfg.GitHubToken,
		Owner:  cfg.Owner,
		Repo:   cfg.Repo,
		Branch: cmp.Or(os.Getenv("REPO_BRANCH"), "main"),
	}
}

// startAssistant runs the Discord assistant beside the HTTP server. It needs
// the repo token and a bot token; without either it stays off and the rest
// of the service is unaffected. The model key is optional: with none, every
// message still lands in the inbox, unsorted.
func startAssistant(cfg captureapi.Config) {
	token := os.Getenv("DISCORD_BOT_TOKEN")
	if token == "" || cfg.GitHubToken == "" {
		log.Print("assistant: DISCORD_BOT_TOKEN or GITHUB_TOKEN unset; Discord assistant disabled")
		return
	}
	bot, err := discordbot.New(discordbot.Config{
		Token:        token,
		GuildID:      os.Getenv("DISCORD_GUILD_ID"),
		UserID:       os.Getenv("DISCORD_USER_ID"),
		CasaChannel:  os.Getenv("DISCORD_CASA_CHANNEL"),
		ScoreChannel: os.Getenv("DISCORD_SCORE_CHANNEL"),
	})
	if err != nil {
		log.Printf("WARNING: assistant disabled: %v", err)
		return
	}
	svc := &claudia.Service{
		Files: repoClient(cfg),
		Store: assistantStore(),
		Out:   bot,
	}
	if os.Getenv("ANTHROPIC_API_KEY") == "" {
		log.Print("assistant: ANTHROPIC_API_KEY unset; messages go to the inbox unsorted")
	} else {
		svc.Sorter = &claudia.ClaudeSorter{
			Client: anthropic.NewClient(), // reads ANTHROPIC_API_KEY from the environment
			Model:  cmp.Or(os.Getenv("SORT_MODEL"), claudia.DefaultSortModel),
		}
	}
	bot.Core = svc
	go bot.Run(context.Background())
	log.Print("assistant: Discord assistant starting")
}

// assistantStore keeps the assistant's state on the Fly volume. With no
// writable volume it falls back to memory, which works until a restart
// forgets the day's taps; the log says so.
func assistantStore() claudia.StateStore {
	path := cmp.Or(os.Getenv("ASSISTANT_STATE"), "/data/claudia-state.json")
	probe, err := os.CreateTemp(filepath.Dir(path), ".probe-*")
	if err != nil {
		log.Printf("WARNING: assistant state is in memory only (%v); mount a volume at %s", err, filepath.Dir(path))
		return &claudia.MemoryStore{}
	}
	probe.Close()
	os.Remove(probe.Name())
	return claudia.StateFile{Path: path}
}

func buildAgent(cfg captureapi.Config) http.Handler {
	if os.Getenv("ANTHROPIC_API_KEY") == "" {
		log.Print("WARNING: ANTHROPIC_API_KEY missing; /agent serves 503 until it is set")
		return agent.Unconfigured()
	}
	store := repoClient(cfg)
	a := &agent.Agent{
		Client: anthropic.NewClient(), // reads ANTHROPIC_API_KEY from the environment
		Store:  store,
		Model:  cmp.Or(os.Getenv("AGENT_MODEL"), "claude-haiku-4-5"),
	}
	return &agent.Handler{Runner: a}
}

// buildAuth returns the configured Google sign-in, or nil when the OAuth
// client and session key are unset (the app-token path stays in force).
func buildAuth() *auth.Auth {
	clientID := os.Getenv("GOOGLE_CLIENT_ID")
	clientSecret := os.Getenv("GOOGLE_CLIENT_SECRET")
	sessionKey := os.Getenv("SESSION_KEY")
	if clientID == "" || clientSecret == "" || sessionKey == "" {
		log.Print("auth: GOOGLE_CLIENT_ID/SECRET or SESSION_KEY unset; Google sign-in disabled")
		return nil
	}
	a, err := auth.New(auth.Config{
		ClientID:      clientID,
		ClientSecret:  clientSecret,
		SessionKey:    []byte(sessionKey),
		RedirectURL:   cmp.Or(os.Getenv("OAUTH_REDIRECT_URL"), "https://api.merlmartin.com/auth/callback"),
		SuccessURL:    cmp.Or(os.Getenv("OAUTH_SUCCESS_URL"), "https://merlmartin.com/capture/"),
		CookieDomain:  cmp.Or(os.Getenv("COOKIE_DOMAIN"), "merlmartin.com"),
		AllowedEmails: strings.Split(cmp.Or(os.Getenv("ALLOWED_EMAILS"), "mmartin777@gmail.com,merl@bennusystems.com"), ","),
	})
	if err != nil {
		log.Printf("WARNING: auth disabled: %v", err)
		return nil
	}
	log.Print("auth: Google sign-in enabled")
	return a
}

func degraded() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"server not configured: set GITHUB_TOKEN, APP_TOKEN, and ANTHROPIC_API_KEY secrets"}`, http.StatusServiceUnavailable)
	})
	return mux
}
