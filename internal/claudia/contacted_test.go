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
	// One row, for the first person still open: Taylor.
	if len(chase.Rows) != 1 || chase.Rows[0][0].ID != "chase:sent:1:2026-12-04" {
		t.Errorf("rows = %+v, want Taylor's row only", chase.Rows)
	}
	if !strings.Contains(chase.Text, "\nNext: **Taylor Wellman**") {
		t.Errorf("chase text = %q", chase.Text)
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

const contactedHeader = "# Contacted\n\nRules here.\n\n## Log\n\n"

func TestSentTapWritesOneContactedLine(t *testing.T) {
	f := newFixture(t)
	f.files.files[pathContacted] = contactedHeader
	f.tickAt(8, 31)
	f.clock = at(9, 7)

	res := f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-04", "m1")
	if res.After == nil {
		t.Fatal("a Sent tap should write the contacted line after the ack")
	}
	res.After(context.Background())
	want := contactedHeader + "- 2026-12-04 09:07 | Tammy Abernethy | sent, tapped Sent in Discord\n"
	if got := f.files.files[pathContacted]; got != want {
		t.Fatalf("contacted.md:\n%q\nwant:\n%q", got, want)
	}

	// A repeat tap, and a restart that re-reads the list, write nothing more.
	if res := f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-04", "m1"); res.After != nil {
		res.After(context.Background())
	}
	f.tickAt(9, 30)
	if got := f.files.files[pathContacted]; strings.Count(got, "Tammy Abernethy") != 1 {
		t.Errorf("Tammy has more than one line:\n%s", got)
	}
}

func TestContactedLineIsWrittenOncePerPersonPerDay(t *testing.T) {
	f := newFixture(t)
	// Another session already wrote Tammy today, after the bot loaded the list.
	f.tickAt(8, 31)
	f.files.files[pathContacted] = contactedHeader + "- 2026-12-04 08:40 | Tammy Abernethy | emailed from Claude Code\n"
	f.clock = at(8, 32) // before the next five-minute read
	res := f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-04", "m1")
	if res.After != nil {
		res.After(context.Background())
	}
	if got := f.files.files[pathContacted]; strings.Count(got, "Tammy Abernethy") != 1 {
		t.Errorf("a second line was written:\n%s", got)
	}
	// A line from yesterday does not block today's.
	f.files.files[pathContacted] = contactedHeader + "- 2026-12-03 18:00 | Taylor Wellman | sent\n"
	res = f.svc.HandleButton(context.Background(), "chase:sent:1:2026-12-04", "m1")
	res.After(context.Background())
	if got := f.files.files[pathContacted]; strings.Count(got, "Taylor Wellman") != 2 {
		t.Errorf("today's line is missing:\n%s", got)
	}
}

func TestSkipWritesASkippedLine(t *testing.T) {
	f := newFixture(t)
	f.files.files[pathContacted] = contactedHeader
	f.tickAt(8, 31)
	f.clock = at(10, 0)
	res := f.svc.HandleSkip(context.Background(), "chase:skip:3:2026-12-04", "he already called me")
	res.After(context.Background())
	res = f.svc.HandleSkip(context.Background(), "chase:skip:4:2026-12-04", "")
	res.After(context.Background())
	got := f.files.files[pathContacted]
	if !strings.Contains(got, "- 2026-12-04 10:00 | Logan | skipped, he already called me\n") ||
		!strings.Contains(got, "- 2026-12-04 10:00 | J Solinsky | skipped\n") {
		t.Errorf("contacted.md:\n%s", got)
	}
}

func TestTellingClaudiaWritesAContactedLine(t *testing.T) {
	f := newFixture(t)
	f.files.files[pathContacted] = contactedHeader
	f.tickAt(8, 31)
	f.clock = at(13, 15)
	f.sorter.route = Route{Kind: KindPerson, Person: "Taylor", Done: true}
	f.svc.HandleMessage(context.Background(), In{Text: "Emailed Taylor about the January date"})
	if got := f.files.files[pathContacted]; !strings.HasSuffix(got, "- 2026-12-04 13:15 | Taylor Wellman | reached, told Claudia\n") {
		t.Errorf("contacted.md:\n%s", got)
	}
	// A plan is not a reach.
	f.sorter.route = Route{Kind: KindPerson, Person: "Logan", Done: false}
	f.svc.HandleMessage(context.Background(), In{Text: "Need to call Logan tomorrow"})
	if strings.Contains(f.files.files[pathContacted], "Logan") {
		t.Errorf("a plan wrote a contacted line")
	}
}

func TestContactedWriteSurvivesAGitHubOutage(t *testing.T) {
	f := newFixture(t)
	f.files.files[pathContacted] = contactedHeader
	f.tickAt(8, 31)
	f.clock = at(9, 7)
	f.files.fail = true
	res := f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-04", "m1")
	res.After(context.Background())
	if st := f.state(t); st.Chase[0].Status != ChaseSent || len(st.UnsavedContacts) != 1 {
		t.Fatalf("the tap must still count and the line must wait: %+v / %+v", st.Chase[0], st.UnsavedContacts)
	}
	f.files.fail = false
	f.tickAt(9, 20)
	if got := f.files.files[pathContacted]; !strings.HasSuffix(got, "- 2026-12-04 09:07 | Tammy Abernethy | sent, tapped Sent in Discord\n") {
		t.Errorf("the parked line was not written after GitHub came back:\n%s", got)
	}
	if st := f.state(t); len(st.UnsavedContacts) != 0 {
		t.Errorf("queue not cleared: %+v", st.UnsavedContacts)
	}
}

func TestContactedSkippedLineMarksSkipped(t *testing.T) {
	md := "- 2026-12-04 10:00 | Logan | skipped, he called me\n- 2026-12-04 10:01 | Tammy Abernethy | Skipped\n- 2026-12-04 10:02 | Taylor Wellman | sent, tapped Sent in Discord\n"
	got := ParseContacted(md, "2026-12-04")
	if len(got) != 3 || !got[0].Skipped || !got[1].Skipped || got[2].Skipped {
		t.Fatalf("ParseContacted = %+v", got)
	}

	f := newFixture(t)
	f.tickAt(8, 31)
	f.files.files[pathContacted] = md
	f.tickAt(8, 40)
	st := f.state(t)
	if st.Chase[3].Status != ChaseSkipped || st.Chase[0].Status != ChaseSkipped || st.Chase[1].Status != ChaseSent {
		t.Errorf("statuses = %s, %s, %s", st.Chase[3].Status, st.Chase[0].Status, st.Chase[1].Status)
	}
}

func TestNoAfternoonChase(t *testing.T) {
	for _, m := range []Mode{{Kind: ModeFounder}, {Kind: ModeJob, JobStart: 8 * 60, JobEnd: 17 * 60}} {
		for _, s := range Slots(m) {
			if s.ID == "chase-2" || s.At == 15*60+30 {
				t.Errorf("%s mode still has the 15:30 chase: %+v", m.Kind, s)
			}
		}
	}
	if n := len(Slots(Mode{Kind: ModeFounder})); n != 8 {
		t.Errorf("founder day holds %d messages, want 8", n)
	}
	f := newFixture(t)
	f.tickAt(8, 31)
	f.tickAt(12, 30)
	before := len(f.out.sent)
	f.tickAt(15, 31)
	if len(f.out.sent) != before {
		t.Errorf("a message went out at 15:31: %+v", f.out.sent[before:])
	}
}
