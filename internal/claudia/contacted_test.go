package claudia

import (
	"context"
	"strings"
	"testing"
)

func TestParseContacted(t *testing.T) {
	md := `---
tags: [contacted, pulse]
---

# Contacted

- 2026-12-04 14:10 | Tammy Abernethy | emailed the tour dates
- 2026-12-04 | Logan
- 2026-12-03 18:00 | Taylor Wellman | yesterday, does not count
- not a line
- 2026-12-04 15:00 |  | no name
`
	got := ParseContacted(md, "2026-12-04")
	if len(got) != 2 || got[0].Name != "Tammy Abernethy" || got[0].Note != "emailed the tour dates" || got[1].Name != "Logan" {
		t.Errorf("ParseContacted = %+v", got)
	}
}

func TestMatchChase(t *testing.T) {
	chase := []ChaseItem{
		{Name: "Tammy Abernethy", Status: ChaseOpen},
		{Name: "Melissa Villegas Drake", Status: ChaseOpen},
		{Name: "Melissa Montano", Status: ChaseOpen},
		{Name: "Logan", Status: ChaseSent},
	}
	for name, want := range map[string]int{
		"Tammy Abernethy":        0,
		"tammy":                  0,
		"Melissa Villegas Drake": 1,
		"Melissa":                -1, // two open Melissas: no guess
		"Logan":                  -1, // already answered
		"Nobody":                 -1,
		"":                       -1,
	} {
		if got := MatchChase(chase, name); got != want {
			t.Errorf("MatchChase(%q) = %d, want %d", name, got, want)
		}
	}
}

func TestContactedListStopsTheChase(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.files.files[pathContacted] = "# Contacted\n\n- 2026-12-04 10:02 | Tammy Abernethy | emailed from Claude Code\n- 2026-12-04 10:05 | Logan\n"

	f.tickAt(12, 30)
	chase := f.out.last()
	if chase.Slot != SlotChase1 {
		t.Fatalf("last message = %+v", chase)
	}
	if strings.Contains(chase.Text, "Tammy") || strings.Contains(chase.Text, "Logan") {
		t.Errorf("chase names people already handled elsewhere: %q", chase.Text)
	}
	if len(chase.Rows) != 3 {
		t.Errorf("buttons = %d rows, want 3", len(chase.Rows))
	}
	st := f.state(t)
	if st.Chase[0].Status != ChaseSent || !strings.Contains(st.Chase[0].Reason, "emailed from Claude Code") {
		t.Errorf("Tammy = %+v", st.Chase[0])
	}
}

func TestContactedListIsReadAtMostEveryFiveMinutes(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.files.files[pathContacted] = "- 2026-12-04 | Tammy Abernethy\n"
	f.tickAt(8, 32) // read here: Tammy marked
	f.files.files[pathContacted] += "- 2026-12-04 | Logan\n"
	f.tickAt(8, 34) // too soon: Logan still open
	if st := f.state(t); st.Chase[3].Status != ChaseOpen {
		t.Errorf("read again before five minutes passed")
	}
	f.tickAt(8, 38)
	if st := f.state(t); st.Chase[3].Status != ChaseSent {
		t.Errorf("Logan not marked after five minutes")
	}
}

func TestTellingClaudiaAlsoAnswersTheList(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.sorter.route = Route{Kind: KindPerson, Person: "Taylor", Done: true}
	f.svc.HandleMessage(context.Background(), In{Text: "Emailed Taylor about the January date"})

	if st := f.state(t); st.Chase[1].Status != ChaseSent {
		t.Errorf("Taylor = %+v, want sent", st.Chase[1])
	}
	if !strings.Contains(f.files.files["people/taylor-wellman.md"], "Emailed Taylor about the January date") {
		t.Errorf("the note was not filed")
	}

	// A plan is not a send.
	f.sorter.route = Route{Kind: KindPerson, Person: "Logan", Done: false}
	f.svc.HandleMessage(context.Background(), In{Text: "Need to call Logan tomorrow"})
	if st := f.state(t); st.Chase[3].Status != ChaseOpen {
		t.Errorf("a plan marked Logan sent")
	}
}
