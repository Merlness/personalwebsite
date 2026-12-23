package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"personalwebsite/internal/blog"
	"personalwebsite/internal/journey"
	"personalwebsite/internal/pages"
	"personalwebsite/internal/photo"
	"personalwebsite/internal/portfolio"

	"github.com/a-h/templ"
)

func fatal(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func renderPage(outputPath string, page templ.Component) error {
	dir := filepath.Dir(outputPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("creating directory %s: %w", dir, err)
	}

	file, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("creating file %s: %w", outputPath, err)
	}
	defer file.Close()

	return page.Render(context.Background(), file)
}

// generate writes every page of the site into out.
func generate(out string, site pages.Site) error {
	write := func(page templ.Component, err error, address ...string) error {
		name := filepath.Join(append(append([]string{out}, address...), "index.html")...)
		if err != nil {
			return fmt.Errorf("page %s: %w", name, err)
		}
		return renderPage(name, page)
	}
	lists := []struct {
		address string
		build   func() (templ.Component, error)
	}{
		{"", func() (templ.Component, error) { return site.Home(), nil }},
		{"about", func() (templ.Component, error) { return site.About(), nil }},
		{"portfolio", site.PhotographyPage},
		{"blog", site.JournalPage},
		{"journeys", site.JourneysPage},
	}
	for _, list := range lists {
		page, err := list.build()
		if err := write(page, err, list.address); err != nil {
			return err
		}
	}

	categories, err := site.Portfolio.GetCategories()
	if err != nil {
		return fmt.Errorf("loading portfolio categories: %w", err)
	}
	for _, category := range categories {
		page, err := site.CollectionPage(category.Name)
		if err := write(page, err, "portfolio", category.Name); err != nil {
			return err
		}
	}
	posts, err := site.Blog.GetAllPosts()
	if err != nil {
		return fmt.Errorf("loading blog posts: %w", err)
	}
	for _, post := range posts {
		page, err := site.StoryPage(post.Slug)
		if err := write(page, err, "blog", post.Slug); err != nil {
			return err
		}
	}
	journeys, err := site.Journeys.All()
	if err != nil {
		return fmt.Errorf("loading journeys: %w", err)
	}
	for _, trip := range journeys {
		page, err := site.JourneyPage(trip.Slug)
		if err := write(page, err, "journeys", trip.Slug); err != nil {
			return err
		}
	}
	return nil
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}

		destPath := filepath.Join(dst, relPath)

		if info.IsDir() {
			return os.MkdirAll(destPath, info.Mode())
		}

		srcFile, err := os.Open(path)
		if err != nil {
			return err
		}
		defer srcFile.Close()

		dstFile, err := os.Create(destPath)
		if err != nil {
			return err
		}
		defer dstFile.Close()

		_, err = io.Copy(dstFile, srcFile)
		return err
	})
}

func main() {
	outputDir := "dist"

	fmt.Println("Building static site...")

	os.RemoveAll(outputDir)
	fatal(os.MkdirAll(outputDir, 0755))

	portfolioRoot := "content/portfolio_optimized"
	if _, err := os.Stat(portfolioRoot); os.IsNotExist(err) {
		log.Fatal("optimized portfolio not found. Run 'go run cmd/optimize/main.go' first.")
	}

	fatal(generate(outputDir, pages.Site{
		Blog:      blog.NewFilesystemService("content/blog"),
		Portfolio: portfolio.NewFilesystemService(portfolioRoot, "/assets/portfolio"),
		Journeys:  journey.NewFilesystemService("content/journeys", "/assets/portfolio"),
		Photos:    photo.NewLibrary(portfolioRoot, "/assets/portfolio"),
	}))

	fatal(copyDir("static", outputDir))
	fatal(copyDir("internal/assets", filepath.Join(outputDir, "assets")))
	fatal(copyDir("content/portfolio_optimized", filepath.Join(outputDir, "assets/portfolio")))
	fatal(copyDir("content/aboutme_optimized", filepath.Join(outputDir, "assets/aboutme")))

	fatal(os.WriteFile(filepath.Join(outputDir, "CNAME"), []byte("merlmartin.com"), 0644))
	fatal(os.WriteFile(filepath.Join(outputDir, ".nojekyll"), []byte(""), 0644))

	fmt.Println("Build complete! The 'dist' folder is ready to deploy.")
}
