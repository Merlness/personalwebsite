package photo

import (
	"fmt"
	"image"
	"math"
	"strconv"
	"strings"
)

// Palette is the set of page colors that comes from one photo, as #rrggbb.
type Palette struct {
	Ground string `yaml:"ground"` // the page
	Ink    string `yaml:"ink"`    // titles
	Soft   string `yaml:"soft"`   // running text
	Accent string `yaml:"accent"` // links
	Line   string `yaml:"line"`   // thin rules
}

func (p Palette) IsZero() bool { return p.Ground == "" }

// Merge returns p with every color that over sets.
func (p Palette) Merge(over Palette) Palette {
	for _, c := range []struct {
		to   *string
		from string
	}{{&p.Ground, over.Ground}, {&p.Ink, over.Ink}, {&p.Soft, over.Soft}, {&p.Accent, over.Accent}, {&p.Line, over.Line}} {
		if c.from != "" {
			*c.to = c.from
		}
	}
	return p
}

// CSS sets the site color variables. Everything on the page follows them.
func (p Palette) CSS() string {
	if p.IsZero() {
		return ""
	}
	return fmt.Sprintf("--color-bg-primary:%s;--color-text-primary:%s;--color-heading:%s;--color-text-secondary:%s;--color-accent:%s;--color-border:%s",
		p.Ground, p.Ink, p.Ink, p.Soft, p.Accent, p.Line)
}

const hueBins = 24

// FromImage finds the strongest hue of a photo and builds a dark page around
// it. Lightness is fixed, so text always has contrast, whatever the photo.
func FromImage(img image.Image) Palette {
	var weight, satSum [hueBins]float64
	b := img.Bounds()
	step := max(1, b.Dx()/120)
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			r, g, bl, _ := img.At(x, y).RGBA()
			h, s, l := toHSL(float64(r)/65535, float64(g)/65535, float64(bl)/65535)
			w := s * (1 - math.Abs(2*l-1)) // clear color counts, grey and glare do not
			bin := int(h/360*hueBins) % hueBins
			weight[bin] += w
			satSum[bin] += w * s
		}
	}
	best, bestSum := 0, 0.0
	for i := range weight {
		sum := weight[i] + 0.5*(weight[(i+1)%hueBins]+weight[(i+hueBins-1)%hueBins])
		if sum > bestSum {
			best, bestSum = i, sum
		}
	}
	hue, sat := (float64(best)+0.5)*360/hueBins, 0.0
	if weight[best] > 0 {
		sat = satSum[best] / weight[best]
	}
	ground := hex(hue, math.Min(sat, 0.36), 0.075)
	return Palette{
		Ground: ground,
		Ink:    hex(40, 0.55, 0.90), // the warm paper white of the site
		Soft:   hex(hue, math.Min(sat*0.5, 0.22), 0.77),
		Accent: Readable(hex(hue, math.Min(sat+0.25, 0.85), 0.72), ground, 7),
		Line:   hex(hue, math.Min(sat, 0.28), 0.24),
	}
}

// Readable returns color, moved toward black or white until it reaches the
// wanted contrast on ground.
func Readable(color, ground string, want float64) string {
	r, g, b, ok := parseHex(color)
	if !ok || Contrast(color, ground) >= want {
		return color
	}
	h, s, l := toHSL(r, g, b)
	step := -0.01
	if luminance(ground) < 0.18 {
		step = 0.01
	}
	for l > 0 && l < 1 {
		l += step
		if c := hex(h, s, math.Max(0, math.Min(1, l))); Contrast(c, ground) >= want {
			return c
		}
	}
	return color
}

// Contrast is the WCAG contrast ratio of two #rrggbb colors.
func Contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

func luminance(c string) float64 {
	r, g, b, _ := parseHex(c)
	lin := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

func parseHex(c string) (r, g, b float64, ok bool) {
	n, err := strconv.ParseUint(strings.TrimPrefix(c, "#"), 16, 32)
	if err != nil || len(c) != 7 {
		return 0, 0, 0, false
	}
	return float64(n>>16&255) / 255, float64(n>>8&255) / 255, float64(n&255) / 255, true
}

func toHSL(r, g, b float64) (h, s, l float64) {
	hi, lo := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	l = (hi + lo) / 2
	d := hi - lo
	if d == 0 {
		return 0, 0, l
	}
	s = d / (1 - math.Abs(2*l-1))
	switch hi {
	case r:
		h = math.Mod((g-b)/d+6, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60, s, l
}

func hex(h, s, l float64) string {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch int(h/60) % 6 {
	case 0:
		r, g = c, x
	case 1:
		r, g = x, c
	case 2:
		g, b = c, x
	case 3:
		g, b = x, c
	case 4:
		r, b = x, c
	default:
		r, b = c, x
	}
	to := func(v float64) int { return int(math.Round((v + m) * 255)) }
	return fmt.Sprintf("#%02x%02x%02x", to(r), to(g), to(b))
}
