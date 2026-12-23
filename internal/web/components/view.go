package components

import (
	"fmt"
	"net/url"
	"personalwebsite/internal/blog"
	"personalwebsite/internal/journey"
	"personalwebsite/internal/photo"
	"personalwebsite/internal/portfolio"
	"strings"

	"github.com/a-h/templ"
)

const siteURL = "https://merlmartin.com"

// Page is what the head of every page needs.
type Page struct {
	Title       string
	Description string
	Path        string // address on the site, with the slash at the end
	Image       string // share picture, "" means the one of the site
	Colors      photo.Palette
	Opening     bool // the page starts with a full-width photo under the header
	Home        bool // the star chart, which has its own way to leave a page
}

func (p Page) canonical() string { return siteURL + p.Path }

func (p Page) share() string {
	if p.Image == "" {
		return siteURL + "/assets/share.jpg"
	}
	return siteURL + p.Image
}

// Story is a post with its lead photo, its colors, and a body that is ready to
// show: the lead photo is taken out, the others load at the right size.
type Story struct {
	blog.Post
	LeadPhoto photo.Photo
	Palette   photo.Palette
	Body      string
}

func StoryURL(slug string) string { return "/blog/" + slug + "/" }

func (s Story) meta() string {
	date := s.Date.Format("January 2, 2006")
	if s.Place == "" {
		return date
	}
	return date + " · " + s.Place
}

// Collection is a photo category with its cover and colors.
type Collection struct {
	portfolio.Category
	Cover   photo.Photo
	Palette photo.Palette
}

func (c Collection) URL() string { return "/portfolio/" + c.Name + "/" }

func (c Collection) count() string {
	if len(c.Images) == 1 {
		return "1 photo"
	}
	return fmt.Sprintf("%d photos", len(c.Images))
}

// Shot is one photo in a collection. Caption is set only when a trip or a
// story already says what the photo shows.
type Shot struct {
	photo.Photo
	Caption  string
	StoryURL string
}

// Trip is a journey with its cover photo.
type Trip struct {
	journey.Journey
	CoverPhoto photo.Photo
}

// photoStyle paints the small copy under the large one. The small copy is in
// the browser already when a visitor comes from a list, so the opening is
// never empty while the large copy loads.
func photoStyle(p photo.Photo) templ.SafeCSS {
	address := strings.NewReplacer("(", "%28", ")", "%29", "'", "%27").Replace((&url.URL{Path: p.Small()}).EscapedPath())
	return templ.SafeCSS(fmt.Sprintf("background-image:url(%s);background-position:%s;", address, p.Position()))
}

func size(n int) string { return fmt.Sprint(n) }
