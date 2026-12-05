package claudia

import (
	"context"
	"reflect"
	"testing"
)

const whyFixture = `---
tags: [assistant]
---
# Why

- not a line, it sits above the Lines section

## Lines

<!-- One line per bullet. Write them in your own words. -->
-   Make the family proud.
-
- Build the thing that pays for the life.
<!--
- a commented-out line
-->
- <!-- a commented bullet -->

## Notes
- also not a line
`

func TestParseWhy(t *testing.T) {
	got := ParseWhy(whyFixture)
	want := []string{"Make the family proud.", "Build the thing that pays for the life."}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseWhy = %q, want %q", got, want)
	}
	for _, md := range []string{"", "# Why\n\n## Lines\n\n<!-- add lines here -->\n", "# Why\n- a line outside the section\n"} {
		if got := ParseWhy(md); len(got) != 0 {
			t.Errorf("ParseWhy(%q) = %q, want none", md, got)
		}
	}
}

func motivationFixture(t *testing.T) *fixture {
	t.Helper()
	f := newBareFixture(t)
	f.files.files[dirSouls+"/arnold.md"] = "---\nname: Arnold\n---\n## Lines\n### motivation\n- UP ONE\n- UP TWO\n### hard-motivation\n- EASY\n"
	f.files.files[pathWhy] = whyFixture
	return f
}

func TestMotivationGoesOutAt715WithAWhyLine(t *testing.T) {
	f := motivationFixture(t)
	f.tickAt(7, 14)
	if len(f.out.sent) != 0 {
		t.Fatalf("sent before 7:15: %+v", f.out.sent)
	}
	f.tickAt(7, 15)
	if len(f.out.sent) != 1 {
		t.Fatalf("7:15: sent %d, want 1", len(f.out.sent))
	}
	o := f.out.last()
	if o.Voice != Arnold || o.Channel != ChannelCasa || o.Rows != nil || o.Slot != SlotMotivation || o.Pending != "" {
		t.Errorf("motivation = %+v", o)
	}
	if o.Text != "UP ONE\n\nYour why: Make the family proud." {
		t.Errorf("text = %q", o.Text)
	}
	// It fires once a day.
	f.tickAt(7, 20)
	if len(f.out.sent) != 1 {
		t.Fatalf("motivation fired twice")
	}

	// The why line moves one step a day and wraps after the last one.
	want := []string{
		"UP TWO\n\nYour why: Build the thing that pays for the life.",
		"UP ONE\n\nYour why: Make the family proud.",
	}
	for day, w := range want {
		f.clock = at(7, 15, day+1)
		f.svc.Tick(context.Background())
		if got := f.out.last().Text; got != w {
			t.Errorf("day %d: text = %q, want %q", day+2, got, w)
		}
	}
}

func TestMotivationWithoutAWhyFile(t *testing.T) {
	f := newBareFixture(t)
	f.tickAt(7, 15)
	if len(f.out.sent) != 1 || f.out.last().Text != fallback["motivation"] {
		t.Fatalf("no why file: sent %+v, want the plain line alone", f.out.sent)
	}

	// An empty Lines section is the same as no file.
	g := newBareFixture(t)
	g.files.files[pathWhy] = "# Why\n\n## Lines\n\n<!-- add lines here -->\n"
	g.tickAt(7, 15)
	if len(g.out.sent) != 1 || g.out.last().Text != fallback["motivation"] {
		t.Fatalf("empty why file: sent %+v", g.out.sent)
	}

	// GitHub down: the message still goes out with the built-in line.
	h := newBareFixture(t)
	h.files.fail = true
	h.tickAt(7, 15)
	if len(h.out.sent) != 1 || h.out.last().Text != fallback["motivation"] {
		t.Fatalf("GitHub down: sent %+v", h.out.sent)
	}
}

func TestMotivationKeepsTheLastWhyWhenGitHubFails(t *testing.T) {
	f := motivationFixture(t)
	f.tickAt(7, 15)
	f.files.fail = true
	f.clock = at(7, 15, 1)
	f.svc.Tick(context.Background())
	if got := f.out.last().Text; got != "UP TWO\n\nYour why: Build the thing that pays for the life." {
		t.Errorf("text with GitHub down = %q", got)
	}
}

func TestMotivationRespectsQuietAndHardWeek(t *testing.T) {
	f := motivationFixture(t)
	f.clock = at(7, 5)
	f.svc.HandleMessage(context.Background(), In{Text: "hard week"})
	f.svc.HandleMessage(context.Background(), In{Text: "quiet until 8"})
	before := len(f.out.sent)
	f.tickAt(7, 15)
	if len(f.out.sent) != before {
		t.Fatalf("sent during quiet: %+v", f.out.sent[before:])
	}
	// Inside its window after the quiet ends, with the hard-week line.
	f.tickAt(8, 1)
	if len(f.out.sent) != before+1 || f.out.last().Text != "EASY\n\nYour why: Make the family proud." {
		t.Fatalf("after quiet: %+v", f.out.sent[before:])
	}

	// A quiet that runs past the window drops the message for the day.
	g := motivationFixture(t)
	g.clock = at(7, 5)
	g.svc.HandleMessage(context.Background(), In{Text: "quiet until 9"})
	before = len(g.out.sent)
	g.tickAt(9, 1)
	for _, o := range g.out.sent[before:] {
		if o.Slot == SlotMotivation {
			t.Errorf("a stale motivation went out at 9:01: %+v", o)
		}
	}
}
