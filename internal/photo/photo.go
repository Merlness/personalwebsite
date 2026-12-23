// Package photo knows the published photos: where the small and large copies
// are, how big they are, and which page colors belong to them.
package photo

import (
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

// Photo is one published photo. Path has no extension and no size.
type Photo struct {
	Path  string // "/assets/portfolio/Alaska/last"
	Ext   string // ".jpg"
	W, H  int    // size of the large copy, 0 when it is not known
	Alt   string
	Focus string // CSS object-position for crops, "" means the middle
}

func (p Photo) Exists() bool   { return p.Path != "" }
func (p Photo) Small() string  { return p.Path + "_w600" + p.Ext }
func (p Photo) Large() string  { return p.Path + "_w1600" + p.Ext }
func (p Photo) Tall() bool     { return p.H > p.W }
func (p Photo) SrcSet() string { return p.Small() + " 600w, " + p.Large() + " 1600w" }

// Ratio is width over height, or 3:2 when the size is not known.
func (p Photo) Ratio() float64 {
	if p.W == 0 || p.H == 0 {
		return 1.5
	}
	return float64(p.W) / float64(p.H)
}

// Position is the CSS object-position of the crop.
func (p Photo) Position() string {
	if p.Focus == "" {
		return "50% 50%"
	}
	return p.Focus
}

// Library finds photos on disk. Sizes and colors are read once per photo.
type Library struct {
	root, prefix string
	mu           sync.Mutex
	sizes        map[string][2]int
	palettes     map[string]Palette
}

// NewLibrary reads photos from root and serves them under prefix.
func NewLibrary(root, prefix string) *Library {
	return &Library{root: root, prefix: prefix, sizes: map[string][2]int{}, palettes: map[string]Palette{}}
}

// Find returns the photo at a web path such as "/assets/portfolio/Alaska/last.jpg".
func (l *Library) Find(webPath string) Photo {
	if webPath == "" {
		return Photo{}
	}
	ext := path.Ext(webPath)
	if ext == "" {
		ext = ".jpg"
	}
	p := Photo{Path: strings.TrimSuffix(webPath, path.Ext(webPath)), Ext: ext}

	l.mu.Lock()
	defer l.mu.Unlock()
	size, known := l.sizes[p.Path]
	if !known {
		if file, err := l.open(p.Large()); err == nil {
			if cfg, _, err := image.DecodeConfig(file); err == nil {
				size = [2]int{cfg.Width, cfg.Height}
			}
			file.Close()
		}
		l.sizes[p.Path] = size
	}
	p.W, p.H = size[0], size[1]
	return p
}

// Palette returns the page colors that belong to a photo, or the zero Palette
// when the photo cannot be read. The page then keeps the colors of the site.
func (l *Library) Palette(p Photo) Palette {
	l.mu.Lock()
	defer l.mu.Unlock()
	if known, ok := l.palettes[p.Path]; ok {
		return known
	}
	var palette Palette
	if file, err := l.open(p.Small()); err == nil {
		if img, _, err := image.Decode(file); err == nil {
			palette = FromImage(img)
		}
		file.Close()
	}
	l.palettes[p.Path] = palette
	return palette
}

func (l *Library) open(webPath string) (*os.File, error) {
	rel, ok := strings.CutPrefix(webPath, l.prefix+"/")
	if !ok || strings.Contains(rel, "..") {
		return nil, fmt.Errorf("photo %q is not in %s", webPath, l.prefix)
	}
	return os.Open(filepath.Join(l.root, filepath.FromSlash(rel)))
}
