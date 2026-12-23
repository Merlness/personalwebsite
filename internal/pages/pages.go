// Package pages puts the content of the site together, page by page. The
// server and the static export both use it, so they always show the same thing.
package pages

import (
	"personalwebsite/internal/blog"
	"personalwebsite/internal/journey"
	"personalwebsite/internal/photo"
	"personalwebsite/internal/portfolio"
	"personalwebsite/internal/web/components"

	"github.com/a-h/templ"
)

type Site struct {
	Blog      blog.Service
	Portfolio portfolio.Service
	Journeys  journey.Service
	Photos    *photo.Library
}

func (s Site) Home() templ.Component  { return components.Home() }
func (s Site) About() templ.Component { return components.About() }

func (s Site) PhotographyPage() (templ.Component, error) {
	categories, err := s.Portfolio.GetCategories()
	if err != nil {
		return nil, err
	}
	collections, adventures := portfolio.GroupCategories(categories)
	return components.Portfolio(s.collections(collections, ""), s.collections(adventures, "")), nil
}

func (s Site) CollectionPage(name string) (templ.Component, error) {
	category, err := s.Portfolio.GetCategory(name)
	if err != nil {
		return nil, err
	}
	all, err := s.Portfolio.GetCategories()
	if err != nil {
		return nil, err
	}
	captions, stories, err := s.knownPhotos()
	if err != nil {
		return nil, err
	}

	collection := s.collection(category)
	collection.Palette = s.Photos.Palette(collection.Cover)
	shots := make([]components.Shot, 0, len(category.Images))
	for _, img := range category.Images {
		shot := components.Shot{Photo: s.Photos.Find(img.Path + img.Ext), Caption: captions[img.Path]}
		if slug := stories[img.Path]; slug != "" {
			shot.StoryURL = components.StoryURL(slug)
		}
		shots = append(shots, shot)
	}
	return components.PortfolioCategory(collection, shots, s.collections(all, name)), nil
}

func (s Site) JournalPage() (templ.Component, error) {
	posts, err := s.Blog.GetAllPosts()
	if err != nil {
		return nil, err
	}
	stories := make([]components.Story, 0, len(posts))
	for _, post := range posts {
		stories = append(stories, s.story(post))
	}
	return components.BlogList(stories), nil
}

func (s Site) StoryPage(slug string) (templ.Component, error) {
	post, err := s.Blog.GetPost(slug)
	if err != nil {
		return nil, err
	}
	posts, err := s.Blog.GetAllPosts()
	if err != nil {
		return nil, err
	}
	return components.BlogPost(s.story(post), s.onward(posts, slug)), nil
}

func (s Site) JourneysPage() (templ.Component, error) {
	journeys, err := s.Journeys.All()
	if err != nil {
		return nil, err
	}
	trips := make([]components.Trip, 0, len(journeys))
	for _, j := range journeys {
		trips = append(trips, components.Trip{Journey: j, CoverPhoto: s.Photos.Find(j.Cover)})
	}
	return components.JourneyList(trips), nil
}

func (s Site) JourneyPage(slug string) (templ.Component, error) {
	trip, err := s.Journeys.Get(slug)
	if err != nil {
		return nil, err
	}
	return components.JourneyPage(trip), nil
}

func (s Site) collection(category portfolio.Category) components.Collection {
	c := components.Collection{Category: category}
	if category.CoverImage.Path != "" {
		c.Cover = s.Photos.Find(category.CoverImage.Path + category.CoverImage.Ext)
		c.Cover.Focus = category.CoverFocus()
	}
	return c
}

// collections prepares the cards of every category but the one named skip.
func (s Site) collections(categories []portfolio.Category, skip string) []components.Collection {
	var out []components.Collection
	for _, category := range categories {
		if category.Name != skip {
			out = append(out, s.collection(category))
		}
	}
	return out
}

// story prepares a post: its lead photo, the colors of that photo with any
// hand-set colors on top, and the body without the lead photo.
func (s Site) story(post blog.Post) components.Story {
	lead := s.Photos.Find(post.Lead())
	lead.Focus = post.Focus
	body, alt := takeLead(post.Content, post.Lead())
	lead.Alt = alt
	return components.Story{
		Post:      post,
		LeadPhoto: lead,
		Palette:   s.Photos.Palette(lead).Merge(post.Colors),
		Body:      s.figures(body),
	}
}

// onward picks the story for the foot of a story: the next one in time. The
// newest story leads back to the first, so the season can be read from the top.
func (s Site) onward(posts []blog.Post, slug string) *components.Onward {
	if len(posts) < 2 {
		return nil
	}
	if newer, _ := blog.FindNeighbors(posts, slug); newer != nil {
		return &components.Onward{Label: "Next story", Story: s.story(*newer)}
	}
	return &components.Onward{Label: "The first story", Story: s.story(posts[len(posts)-1])}
}

// knownPhotos collects what the site already says about its photos: a caption
// from the trip stop or the story that shows a photo, and the story it is in.
func (s Site) knownPhotos() (captions, stories map[string]string, err error) {
	posts, err := s.Blog.GetAllPosts()
	if err != nil {
		return nil, nil, err
	}
	journeys, err := s.Journeys.All()
	if err != nil {
		return nil, nil, err
	}
	captions = map[string]string{}
	for _, post := range posts {
		for path, alt := range imageAlts(post.Content) {
			captions[path] = alt
		}
	}
	for _, j := range journeys {
		for _, stop := range j.Stops {
			for _, p := range stop.PhotoURLs {
				captions[p.Path] = stop.Name + ", " + stop.Region
			}
		}
	}
	return captions, blog.BuildPhotoToBlogMap(posts), nil
}
