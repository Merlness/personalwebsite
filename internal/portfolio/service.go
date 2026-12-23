package portfolio

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var ErrCategoryNotFound = errors.New("category not found")

type Image struct {
	Path string
	Ext  string
}

type Category struct {
	Name       string
	Group      string
	Images     []Image
	CoverImage Image
}

var wordStart = regexp.MustCompile(`([a-z])([A-Z0-9])`)

// Title is the name for people: "RoadTrip2020" reads "Road Trip 2020". The
// address keeps the folder name.
func (c Category) Title() string {
	return wordStart.ReplaceAllString(c.Name, "$1 $2")
}

// coverFocus keeps the subject in view where a cover is cropped wide.
var coverFocus = map[string]string{
	"Alaska":       "62% 100%",
	"People":       "74% 22%",
	"RoadTrip2020": "50% 14%",
	"Wildlife":     "42% 62%",
}

// CoverFocus is the CSS object-position of the cover photo.
func (c Category) CoverFocus() string { return coverFocus[c.Name] }

type Service interface {
	GetCategories() ([]Category, error)
	GetCategory(name string) (Category, error)
}

type filesystemService struct {
	root          string
	webPathPrefix string
}

func NewFilesystemService(root, webPathPrefix string) Service {
	return &filesystemService{
		root:          root,
		webPathPrefix: webPathPrefix,
	}
}

func (s *filesystemService) GetCategory(name string) (Category, error) {
	// Security check: simple check to prevent directory traversal
	if strings.Contains(name, "..") || strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return Category{}, ErrCategoryNotFound
	}

	// Check if directory exists
	dirPath := filepath.Join(s.root, name)
	info, err := os.Stat(dirPath)
	if err != nil {
		if os.IsNotExist(err) {
			return Category{}, ErrCategoryNotFound
		}
		return Category{}, err
	}

	if !info.IsDir() {
		return Category{}, ErrCategoryNotFound
	}

	return s.scanCategory(name)
}

var preferredOrder = []string{"Landscape", "People", "Wildlife", "Structures"}

var adventureCategories = map[string]bool{"Alaska": true, "RoadTrip2020": true}

func groupForCategory(name string) string {
	if adventureCategories[name] {
		return "adventure"
	}
	return "portfolio"
}

func GroupCategories(categories []Category) ([]Category, []Category) {
	var portfolioCategories []Category
	var adventureCats []Category
	for _, cat := range categories {
		if cat.Group == "adventure" {
			adventureCats = append(adventureCats, cat)
		} else {
			portfolioCategories = append(portfolioCategories, cat)
		}
	}
	return portfolioCategories, adventureCats
}

func (s *filesystemService) GetCategories() ([]Category, error) {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return nil, err
	}

	existingDirs := make(map[string]bool)
	for _, entry := range entries {
		if entry.IsDir() {
			existingDirs[entry.Name()] = true
		}
	}

	var categories []Category

	for _, catName := range preferredOrder {
		if existingDirs[catName] {
			cat, err := s.scanCategory(catName)
			if err != nil {
				return nil, err
			}
			cat.Group = groupForCategory(catName)
			categories = append(categories, cat)
			delete(existingDirs, catName)
		}
	}

	remaining := make([]string, 0, len(existingDirs))
	for dirName := range existingDirs {
		remaining = append(remaining, dirName)
	}
	sort.Strings(remaining)

	for _, catName := range remaining {
		cat, err := s.scanCategory(catName)
		if err != nil {
			return nil, err
		}
		cat.Group = groupForCategory(catName)
		categories = append(categories, cat)
	}

	return categories, nil
}

func (s *filesystemService) scanCategory(categoryName string) (Category, error) {
	dirPath := filepath.Join(s.root, categoryName)
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return Category{}, err
	}

	var images []Image

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := entry.Name()
		ext := strings.ToLower(filepath.Ext(name))

		if strings.Contains(name, "_w600") || strings.Contains(name, "_w1600") {
			continue
		}

		if ext == ".jpg" || ext == ".jpeg" || ext == ".png" {
			baseName := strings.TrimSuffix(name, ext)
			imgPath := filepath.Join(s.webPathPrefix, categoryName, baseName)

			images = append(images, Image{Path: imgPath, Ext: ext})
		}
	}

	sort.Slice(images, func(idx, jdx int) bool {
		return images[idx].Path < images[jdx].Path
	})

	var coverImage Image
	if len(images) > 0 {
		coverImage = images[len(images)-1]
	}

	return Category{
		Name:       categoryName,
		Images:     images,
		CoverImage: coverImage,
	}, nil
}
