package web

import (
	"errors"
	"net/http"
	"personalwebsite/internal/blog"
	"personalwebsite/internal/journey"
	"personalwebsite/internal/pages"
	"personalwebsite/internal/photo"
	"personalwebsite/internal/portfolio"
	"strings"

	"github.com/a-h/templ"
)

type ServerConfig struct {
	PortfolioAssetsPath string
	AboutmeAssetsPath   string
	CSSAssetsPath       string
	JourneysPath        string
}

func NewServer(blogService blog.Service, portfolioService portfolio.Service, serverConfig ServerConfig) http.Handler {
	mux := http.NewServeMux()
	site := pages.Site{
		Blog:      blogService,
		Portfolio: portfolioService,
		Journeys:  journey.NewFilesystemService(serverConfig.JourneysPath, "/assets/portfolio"),
		Photos:    photo.NewLibrary(serverConfig.PortfolioAssetsPath, "/assets/portfolio"),
	}

	mux.HandleFunc("/", func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/" {
			http.NotFound(writer, request)
			return
		}
		site.Home().Render(request.Context(), writer)
	})
	mux.HandleFunc("GET /about", func(writer http.ResponseWriter, request *http.Request) {
		site.About().Render(request.Context(), writer)
	})
	mux.HandleFunc("GET /portfolio", page(func(*http.Request) (templ.Component, error) { return site.PhotographyPage() }))
	mux.HandleFunc("GET /portfolio/{category}", page(func(r *http.Request) (templ.Component, error) { return site.CollectionPage(r.PathValue("category")) }))
	mux.HandleFunc("GET /blog", page(func(*http.Request) (templ.Component, error) { return site.JournalPage() }))
	mux.HandleFunc("GET /blog/{slug}", page(func(r *http.Request) (templ.Component, error) { return site.StoryPage(r.PathValue("slug")) }))
	mux.HandleFunc("GET /journeys", page(func(*http.Request) (templ.Component, error) { return site.JourneysPage() }))
	mux.HandleFunc("GET /journeys/{slug}", page(func(r *http.Request) (templ.Component, error) { return site.JourneyPage(r.PathValue("slug")) }))

	// The export copies static/ to the root of the site. Locally only this file is needed.
	mux.HandleFunc("GET /favicon.ico", func(writer http.ResponseWriter, request *http.Request) {
		http.ServeFile(writer, request, "static/favicon.ico")
	})

	imageHandler := NewImageHandler(serverConfig.PortfolioAssetsPath)
	mux.Handle("/assets/portfolio/", http.StripPrefix("/assets/portfolio/", imageHandler))

	mux.Handle("/assets/aboutme/", http.StripPrefix("/assets/aboutme/", http.FileServer(http.Dir(serverConfig.AboutmeAssetsPath))))

	fileHandler := http.StripPrefix("/assets/", http.FileServer(http.Dir(serverConfig.CSSAssetsPath)))
	mux.Handle("/assets/", http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasSuffix(request.URL.Path, ".css") {
			writer.Header().Set("Content-Type", "text/css")
		}
		fileHandler.ServeHTTP(writer, request)
	}))

	return withoutTrailingSlash(mux)
}

// page renders a page, or answers 404 when its content does not exist.
func page(build func(*http.Request) (templ.Component, error)) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		component, err := build(request)
		switch {
		case errors.Is(err, portfolio.ErrCategoryNotFound), errors.Is(err, blog.ErrPostNotFound), errors.Is(err, journey.ErrNotFound):
			http.NotFound(writer, request)
		case err != nil:
			http.Error(writer, "Failed to load the page", http.StatusInternalServerError)
		default:
			component.Render(request.Context(), writer)
		}
	}
}

// withoutTrailingSlash answers "/blog/" like "/blog". The live site is a set of
// folders, so its links end in a slash, and the local server must accept them.
func withoutTrailingSlash(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if p := request.URL.Path; len(p) > 1 && strings.HasSuffix(p, "/") && !strings.HasPrefix(p, "/assets/") {
			request = request.Clone(request.Context())
			request.URL.Path = strings.TrimRight(p, "/")
			if request.URL.Path == "" {
				request.URL.Path = "/"
			}
		}
		next.ServeHTTP(writer, request)
	})
}
