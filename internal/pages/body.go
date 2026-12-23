package pages

import (
	"fmt"
	"html"
	"path"
	"regexp"
	"strings"
)

// Markdown turns a photo on its own line into exactly this.
var photoLine = regexp.MustCompile(`<p><img src="(/assets/portfolio/[^"]+)" alt="([^"]*)"\s*/?></p>`)

// takeLead removes the lead photo from a story body, because the story opens
// on it already, and returns its description.
func takeLead(body, lead string) (rest, alt string) {
	for _, m := range photoLine.FindAllStringSubmatchIndex(body, -1) {
		if lead != "" && body[m[2]:m[3]] == lead {
			return body[:m[0]] + body[m[1]:], html.UnescapeString(body[m[4]:m[5]])
		}
	}
	return body, ""
}

// figures gives every photo in a story its small and large copy and its size,
// so a phone loads the small one and the text does not jump.
func (s Site) figures(body string) string {
	return photoLine.ReplaceAllStringFunc(body, func(line string) string {
		m := photoLine.FindStringSubmatch(line)
		p := s.Photos.Find(html.UnescapeString(m[1]))
		if p.W == 0 {
			return line
		}
		class := ""
		if p.Tall() {
			class = ` class="tall"`
		}
		return fmt.Sprintf(`<figure%s><img src="%s" srcset="%s" sizes="(max-width: 700px) 45vw, 1000px" width="%d" height="%d" alt="%s" loading="lazy"></figure>`,
			class, html.EscapeString(p.Large()), html.EscapeString(p.SrcSet()), p.W, p.H, m[2])
	})
}

// imageAlts maps each photo in a story, without its extension, to its description.
func imageAlts(body string) map[string]string {
	alts := map[string]string{}
	for _, m := range photoLine.FindAllStringSubmatch(body, -1) {
		src := html.UnescapeString(m[1])
		alts[strings.TrimSuffix(src, path.Ext(src))] = html.UnescapeString(m[2])
	}
	return alts
}
