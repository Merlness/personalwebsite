package web

import (
	"net/http"
	"net/http/httptest"
	"personalwebsite/internal/blog"
	"personalwebsite/internal/portfolio"
	"regexp"
	"strings"
	"testing"
)

// These tests read the real content, because the real photos and stories are
// what the pages are made of.
const photoRoot = "../../content/portfolio_optimized"

func realSite() http.Handler {
	return NewServer(
		blog.NewFilesystemService("../../content/blog"),
		portfolio.NewFilesystemService(photoRoot, "/assets/portfolio"),
		ServerConfig{PortfolioAssetsPath: photoRoot, CSSAssetsPath: "../../internal/assets", JourneysPath: "../../content/journeys"},
	)
}

func get(t *testing.T, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	realSite().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status %d", path, rec.Code)
	}
	return rec.Body.String()
}

func want(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(body, part) {
			t.Errorf("page does not contain %q", part)
		}
	}
}

func reject(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if strings.Contains(body, part) {
			t.Errorf("page still contains %q", part)
		}
	}
}

func TestEveryPage_HasHeadAndMenu(t *testing.T) {
	for _, path := range []string{"/", "/about/", "/portfolio/", "/portfolio/RoadTrip2020/", "/blog/", "/blog/rhythm-of-the-river/", "/journeys/", "/journeys/road-trip-2020/"} {
		body := get(t, path)
		want(t, body,
			`<link rel="canonical" href="https://merlmartin.com`+path+`">`,
			`<meta property="og:image" content="https://merlmartin.com/assets/`,
			`rel="icon"`,
			`<a href="/portfolio/">Photography</a>`, `<a href="/journeys/">Journeys</a>`, `<a href="/blog/">Journal</a>`, `href="https://bennusystems.com"`, `<a href="/about/">About</a>`,
		)
		if regexp.MustCompile(`<meta name="description" content="">`).MatchString(body) {
			t.Errorf("%s has an empty description", path)
		}
		reject(t, body, "Personal Website", "pretext", "alpinejs")
	}
}

func TestTrailingSlash_IsTheSamePage(t *testing.T) {
	if get(t, "/blog/") == "" || !strings.Contains(get(t, "/blog"), "<h1") {
		t.Error("/blog and /blog/ must both answer")
	}
	rec := httptest.NewRecorder()
	realSite().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/blog/nope/", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("/blog/nope/: status %d, want 404", rec.Code)
	}
}

func TestStory_OpensOnItsPhoto(t *testing.T) {
	body := get(t, "/blog/moments-worth-carrying/")
	want(t, body, "data-opening", "July 4, 2018 · Bristol Bay, Alaska", "--color-bg-primary:#1a0d16")
	if n := strings.Count(body, `srcset="/assets/portfolio/Alaska/DSC06226_w600.jpg`); n != 1 {
		t.Errorf("the lead photo is shown %d times, want 1", n)
	}
	if n := strings.Count(body, "<figure"); n != 3 {
		t.Errorf("%d photos in the story, want the other 3", n)
	}
	reject(t, body, `src="/assets/portfolio/Alaska/DSC06228.jpg"`)
}

func TestStory_EndsWithTheNextOne(t *testing.T) {
	for slug, next := range map[string]string{
		"arrival-in-alaska":      "rhythm-of-the-river",
		"rhythm-of-the-river":    "moments-worth-carrying",
		"moments-worth-carrying": "arrival-in-alaska",
	} {
		want(t, get(t, "/blog/"+slug+"/"), `data-to="/blog/`+next+`/"`)
	}
}

func TestStory_WithoutPhotoKeepsThePlainTitle(t *testing.T) {
	srv := NewServer(blog.NewMemoryService(), &mockPortfolioService{}, testServerConfig(t))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/blog/first-post", nil))
	reject(t, rec.Body.String(), `class="opening"`, "tinted", `class="onward"`)
}

func TestCollection_PhotosAreLinksWithDescriptions(t *testing.T) {
	alaska := get(t, "/portfolio/Alaska/")
	links := regexp.MustCompile(`(?s)<a class="shot" href="[^"]+_w1600.jpg".*?</a>`).FindAllString(alaska, -1)
	if len(links) != 16 {
		t.Fatalf("%d photo links, want 16", len(links))
	}
	for _, link := range links {
		if !regexp.MustCompile(`alt="[^"]+"`).MatchString(link) || !strings.Contains(link, "width=") {
			t.Errorf("photo without a description or a size: %s", link)
		}
	}
	want(t, alaska, `data-story="/blog/arrival-in-alaska/"`, "A brown and white dog")

	trip := get(t, "/portfolio/RoadTrip2020/")
	want(t, trip, "<h1>Road Trip 2020</h1>", "La Jolla, Scripps Pier, CA", "36 photos")
}

func TestLists_LeadWithPhotos(t *testing.T) {
	want(t, get(t, "/blog/"), `data-to="/blog/arrival-in-alaska/"`, "last_w600.jpg")
	want(t, get(t, "/journeys/"), "DSC00306_w600.jpg", `class="trip-route"`)
	want(t, get(t, "/portfolio/"), "Road Trip 2020", "41 photos")
}

func TestRoadTrip_LoadsSmallPhotosAndReadableAccents(t *testing.T) {
	body := get(t, "/journeys/road-trip-2020/")
	if n := strings.Count(body, "_w600.jpg 600w"); n != 36 {
		t.Errorf("%d photos have a small copy, want 36", n)
	}
	want(t, body, "data-accent-text=")
	reject(t, body, "See every photo")
}
