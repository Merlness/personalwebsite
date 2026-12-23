package photo

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func solid(w, h int, c color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func writeJPEG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, nil); err != nil {
		t.Fatal(err)
	}
}

func TestFind_ReadsSizeAndNamesBothCopies(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "Alaska"), 0755)
	writeJPEG(t, filepath.Join(root, "Alaska", "last_w1600.jpg"), solid(40, 60, color.White))

	p := NewLibrary(root, "/assets/portfolio").Find("/assets/portfolio/Alaska/last.jpg")

	if p.W != 40 || p.H != 60 || !p.Tall() {
		t.Errorf("size = %dx%d, tall = %v; want 40x60, tall", p.W, p.H, p.Tall())
	}
	if want := "/assets/portfolio/Alaska/last_w600.jpg 600w, /assets/portfolio/Alaska/last_w1600.jpg 1600w"; p.SrcSet() != want {
		t.Errorf("srcset = %q, want %q", p.SrcSet(), want)
	}
}

func TestFind_MissingFileHasNoSize(t *testing.T) {
	lib := NewLibrary(t.TempDir(), "/assets/portfolio")
	p := lib.Find("/assets/portfolio/Alaska/gone.jpg")
	if p.W != 0 || p.Ratio() != 1.5 {
		t.Errorf("missing photo: width %d, ratio %v; want 0 and 1.5", p.W, p.Ratio())
	}
	if !lib.Palette(p).IsZero() {
		t.Error("missing photo must have no palette")
	}
}

func TestOpen_StaysInsideTheLibrary(t *testing.T) {
	lib := NewLibrary(t.TempDir(), "/assets/portfolio")
	for _, path := range []string{"/etc/passwd", "/assets/portfolio/../secret.jpg"} {
		if _, err := lib.open(path); err == nil {
			t.Errorf("open(%q) must fail", path)
		}
	}
}

func TestFromImage_TextIsReadableForAnyColor(t *testing.T) {
	for name, c := range map[string]color.Color{
		"black": color.Black, "white": color.White, "grey": color.Gray{128},
		"red": color.RGBA{255, 0, 0, 255}, "yellow": color.RGBA{255, 255, 0, 255},
		"green": color.RGBA{0, 255, 0, 255}, "blue": color.RGBA{0, 0, 255, 255},
	} {
		p := FromImage(solid(60, 40, c))
		for part, col := range map[string]string{"ink": p.Ink, "soft": p.Soft, "accent": p.Accent} {
			if got := Contrast(col, p.Ground); got < 7 {
				t.Errorf("%s: %s %s on %s has contrast %.2f, want 7", name, part, col, p.Ground, got)
			}
		}
	}
}

func TestFromImage_GroundFollowsThePhoto(t *testing.T) {
	r, _, b, _ := parseHex(FromImage(solid(60, 40, color.RGBA{230, 120, 40, 255})).Ground)
	if r <= b {
		t.Error("an orange photo must give a warm ground")
	}
	r, _, b, _ = parseHex(FromImage(solid(60, 40, color.RGBA{40, 90, 220, 255})).Ground)
	if b <= r {
		t.Error("a blue photo must give a cool ground")
	}
}

func TestReadable(t *testing.T) {
	if got := Readable("#111111", "#ffffff", 4.5); got != "#111111" {
		t.Errorf("a readable color must not change, got %s", got)
	}
	for _, ground := range []string{"#efe6d6", "#0b1220"} {
		if got := Contrast(Readable("#8a7a60", ground, 4.5), ground); got < 4.5 {
			t.Errorf("contrast on %s is %.2f, want 4.5", ground, got)
		}
	}
}
