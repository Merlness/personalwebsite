package claudia

import (
	"context"
	"strings"
	"testing"
)

const gmailTammy = "https://mail.google.com/mail/?authuser=merl@bennusystems.com#all/1a234630ab6c85e0"

// planBrief is the brief after the morning run adds Workout, Money, and a
// Gmail link at the end of each pick line.
const planBrief = `# Daily Brief

Date: 2026-12-04 (Friday. Written by the cloud morning run, single pass.)

## Today

1. **Tammy Abernethy** — new draft, asks her to pick a Jan Tue/Wed morning for a center tour, 1 day. [Gmail](` + gmailTammy + `)
2. **Taylor Wellman** — draft re-confirmed accurate, 30 days. [Gmail](https://evil.example.com/x)
3. **Melissa Villegas Drake** — draft edited, 25 days.

## Workout

Day 1, Absolute Force, 45 minutes. Week: 0 of 3 done.

## Money

Send the Ethos Engineers invoice for the 11/19 training.

## Questions

1. **Kevin Devlin's Monday visit.** Still send the confirmation?
`

func TestParseBriefReadsWorkoutMoneyAndLinks(t *testing.T) {
	b := ParseBrief(planBrief)
	if b.Date != "2026-12-04" || len(b.People) != 3 {
		t.Fatalf("brief = %+v", b)
	}
	if b.Workout != "Day 1, Absolute Force, 45 minutes. Week: 0 of 3 done." {
		t.Errorf("workout = %q", b.Workout)
	}
	if b.Money != "Send the Ethos Engineers invoice for the 11/19 training." {
		t.Errorf("money = %q", b.Money)
	}
	tammy := b.People[0]
	if tammy.Link != gmailTammy || strings.Contains(tammy.Note, "Gmail") || !strings.HasSuffix(tammy.Note, "1 day.") {
		t.Errorf("Tammy = %+v", tammy)
	}
	// A link that is not Gmail is stripped and never used.
	if taylor := b.People[1]; taylor.Link != "" || strings.Contains(taylor.Note, "evil") {
		t.Errorf("Taylor = %+v", taylor)
	}

	// An old brief with neither section still parses.
	old := ParseBrief(briefFixture)
	if old.Workout != "" || old.Money != "" || len(old.People) != 5 || old.People[0].Link != "" {
		t.Errorf("old brief = %+v", old)
	}
}

func TestBriefLinkIsTheFallbackForTheLedgerLink(t *testing.T) {
	chase := []ChaseItem{{Name: "Tammy Abernethy", Link: gmailTammy}, {Name: "Taylor Wellman", Link: gmailTammy}}
	Enrich(chase, map[string]ThreadInfo{
		"tammy-abernethy": {Org: "Center"},                        // no thread id: keep the brief link
		"taylor-wellman":  {Org: "X", Thread: "19a2b3c4d5e6f7a8"}, // the ledger link wins
	})
	if chase[0].Link != gmailTammy || chase[0].Org != "Center" {
		t.Errorf("Tammy = %+v", chase[0])
	}
	if !strings.HasSuffix(chase[1].Link, "#all/19a2b3c4d5e6f7a8") {
		t.Errorf("Taylor = %+v", chase[1])
	}
}

func planFixture(t *testing.T) *fixture {
	f := newFixture(t)
	f.files.files[pathBrief] = planBrief
	return f
}

func TestMorningListCarriesTheBriefLink(t *testing.T) {
	f := planFixture(t)
	f.tickAt(8, 31)
	rows := f.out.last().Rows
	if len(rows) != 1 || len(rows[0]) != 3 || rows[0][2].URL != gmailTammy {
		t.Errorf("Tammy's row = %+v", rows)
	}
	// Taylor comes next. Her link was not Gmail, so her row has no link.
	res := f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-04", "m1")
	if len(res.Rows) != 1 || len(res.Rows[0]) != 2 {
		t.Errorf("Taylor's row has a link it should not: %+v", res.Rows)
	}
}

func TestArnoldNamesTheDayAndLinksTheCard(t *testing.T) {
	f := planFixture(t)
	f.tickAt(8, 31)
	f.tickAt(11, 0)
	ask := f.out.last()
	if ask.Voice != Arnold || !strings.Contains(ask.Text, "Today is Day 1, Absolute Force, 45 minutes. Week: 0 of 3.") {
		t.Fatalf("workout ask = %q", ask.Text)
	}
	if strings.Contains(ask.Text, "0 of 3 done") {
		t.Errorf("the brief's own count leaked in: %q", ask.Text)
	}
	assertWorkoutRows(t, ask.Rows)

	f.tickAt(19, 0)
	check := f.out.last()
	if check.Slot != SlotWorkoutCheck {
		t.Fatalf("last = %+v", check)
	}
	assertWorkoutRows(t, check.Rows)
}

func assertWorkoutRows(t *testing.T, rows [][]Button) {
	t.Helper()
	if len(rows) != 1 || len(rows[0]) != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	r := rows[0]
	if r[0].Label != "Done: full" || r[1].Label != "Not today" || r[2].Label != "Open workout card" || r[2].URL != "https://merlmartin.com/capture/#workout" {
		t.Errorf("rows = %+v", r)
	}
	for _, b := range r {
		if strings.Contains(b.ID, "short") || strings.Contains(b.Label, "15") {
			t.Errorf("a short-session button is back: %+v", b)
		}
	}
}

func TestArnoldWithoutAPlanStillGivesTheWeek(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.tickAt(11, 0)
	if got := f.out.last().Text; !strings.HasSuffix(got, "\nWeek: 0 of 3.") || strings.Contains(got, "Today is") {
		t.Errorf("workout ask = %q", got)
	}
}

func TestHardWeekTargetIsTwo(t *testing.T) {
	f := planFixture(t)
	f.tickAt(8, 31)
	f.clock = at(9, 0)
	f.svc.HandleMessage(context.Background(), In{Text: "hard week"})
	f.tickAt(11, 0)
	if got := f.out.last().Text; !strings.Contains(got, "Week: 0 of 2.") {
		t.Errorf("hard-week ask = %q", got)
	}
	st := f.state(t)
	if got := ScoreText(st); !strings.Contains(got, "Week: 0 of 2.") {
		t.Errorf("score = %q", got)
	}
	if got := WeekPage(st); !strings.Contains(got, "Workouts: 0 of 2.") {
		t.Errorf("week page = %q", got)
	}
}

func TestNewtonNamesTheMoneyActionAndLinksTasks(t *testing.T) {
	f := planFixture(t)
	f.tickAt(8, 31)
	f.tickAt(16, 15)
	ask := f.out.last()
	if ask.Voice != Newton || !strings.Contains(ask.Text, "\nToday's money action: Send the Ethos Engineers invoice for the 11/19 training.") {
		t.Fatalf("money ask = %q", ask.Text)
	}
	r := ask.Rows[0]
	if len(r) != 3 || r[2].Label != "Open tasks" || r[2].URL != "https://merlmartin.com/capture/#tasks" {
		t.Errorf("money row = %+v", r)
	}

	// Without a Money section, the question stands alone but keeps the link.
	g := newFixture(t)
	g.tickAt(8, 31)
	g.tickAt(16, 15)
	if got := g.out.last(); strings.Contains(got.Text, "money action:") || got.Rows[0][2].URL == "" {
		t.Errorf("money ask without a plan = %+v", got)
	}
}

func TestFullTapWritesTheLedger(t *testing.T) {
	f := planFixture(t)
	f.files.files[pathWorkoutLedger] = "# Workout Ledger\n\n## 2026-11-12 | Day 2: Deceleration\n\nOld entry.\n"
	f.tickAt(8, 31)
	f.clock = at(17, 52)
	res := f.svc.HandleButton(context.Background(), "workout:full:2026-12-04", "m2")
	if res.After == nil {
		t.Fatal("a full tap should write the ledger after the ack")
	}
	res.After(context.Background())
	want := "# Workout Ledger\n\n## 2026-11-12 | Day 2: Deceleration\n\nOld entry.\n\n## 2026-12-04 | Day 1: Absolute Force\n\nSource: Discord tap at 17:52. Full session. Loads not reported; log them on the app card.\n"
	if got := f.files.files[pathWorkoutLedger]; got != want {
		t.Errorf("ledger:\n%q\nwant:\n%q", got, want)
	}
	if _, ok := f.files.files[pathWorkoutCapture]; ok {
		t.Errorf("the tap also wrote a workout capture")
	}
	if st := f.state(t); st.Workout != "full" {
		t.Errorf("workout = %q", st.Workout)
	}
}

func TestFullTapLeavesAnAppEntryAlone(t *testing.T) {
	f := planFixture(t)
	appEntry := "# Workout Ledger\n\n## 2026-12-04 | Day 1: Absolute Force\n\n| Chest Press | 3 x 10 | 130 lb |\n"
	f.files.files[pathWorkoutLedger] = appEntry
	f.tickAt(8, 31)
	res := f.svc.HandleButton(context.Background(), "workout:full:2026-12-04", "m2")
	res.After(context.Background())
	if got := f.files.files[pathWorkoutLedger]; got != appEntry {
		t.Errorf("the tap wrote over an entry the app already made:\n%s", got)
	}
}

func TestLedgerLabelFallsBack(t *testing.T) {
	today := "# Today\n\nActive workout selected: Day 3, Lateral Power (week of 11/30, session 2)\n"
	for _, tt := range []struct{ plan, today, want string }{
		{"Day 1, Absolute Force, 45 minutes.", today, "Day 1: Absolute Force"},
		{"", today, "Day 3: Lateral Power"},
		{"Rest day.", "", "Workout"},
		{"", "no marker here", "Workout"},
	} {
		if got := LedgerLabel(tt.plan, tt.today); got != tt.want {
			t.Errorf("LedgerLabel(%q, ...) = %q, want %q", tt.plan, got, tt.want)
		}
	}

	f := newFixture(t) // the old brief has no Workout section
	f.files.files[pathTodayWorkout] = today
	f.tickAt(8, 31)
	res := f.svc.HandleButton(context.Background(), "workout:full:2026-12-04", "m2")
	res.After(context.Background())
	if got := f.files.files[pathWorkoutLedger]; !strings.HasPrefix(got, "## 2026-12-04 | Day 3: Lateral Power\n") {
		t.Errorf("ledger:\n%s", got)
	}
}

func TestOldShortTapCountsNothing(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	res := f.svc.HandleButton(context.Background(), "workout:short:2026-12-04", "m2")
	if res.After != nil || len(res.Rows) != 1 || res.Note == "" {
		t.Fatalf("short tap = %+v", res)
	}
	assertWorkoutRows(t, res.Rows)
	if st := f.state(t); st.Workout != "" {
		t.Errorf("a short tap set workout = %q", st.Workout)
	}
}
