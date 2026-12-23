package pages

import (
	"strings"
	"testing"
)

const body = `<p>One.</p>
<p><img src="/assets/portfolio/A/lead.jpg" alt="Dog &amp; grass"></p>
<p>Two.</p>
<p><img src="/assets/portfolio/A/next.jpg" alt="Boats"></p>`

func TestTakeLead(t *testing.T) {
	rest, alt := takeLead(body, "/assets/portfolio/A/lead.jpg")
	if alt != "Dog & grass" {
		t.Errorf("alt = %q", alt)
	}
	if strings.Contains(rest, "lead.jpg") || !strings.Contains(rest, "next.jpg") || !strings.Contains(rest, "Two.") {
		t.Errorf("only the lead photo must go, got %s", rest)
	}
	if rest, _ := takeLead(body, ""); rest != body {
		t.Error("a story without a lead photo must not change")
	}
}

func TestImageAlts(t *testing.T) {
	alts := imageAlts(body)
	if len(alts) != 2 || alts["/assets/portfolio/A/next"] != "Boats" {
		t.Errorf("alts = %v", alts)
	}
}
