package claudia

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// tasksFixture is tasks.md on Friday 2026-12-04, in the file's real shape.
const tasksFixture = `---
tags: [tasks]
---

# Tasks

- [ ] High | Due: 2026-12-04 | **Above every section.** | Added: 2026-12-01 | Source: manual

## Business

### Grants

- [ ] Low | Due: 2026-12-06 | **Watch for the Meet invite.** From the organizer. | Added: 2026-12-01 | Source: manual
- [x] High | Due: 2026-12-04 | **Done already.** | Added: 2026-12-01 | Source: manual
- [ ] High | Due: 2026-12-06 | **Apply for the Verizon grant.** Two courses first. | Added: 2026-10-08 | Source: keep
- [ ] Medium | Due: 2026-12-05 | Send the deck to Doug, no bold here | Added: 2026-12-02 | Source: manual
- [ ] Low | Due: none | **Someday thing.** | Added: 2026-10-08 | Source: manual
- [ ] High | Due: 2026-12-07 | **Three days out.** | Added: 2026-12-01 | Source: manual

## Personal

- [ ] Medium | Due: 2026-11-30 | **Renew the car registration.** | Added: 2026-11-01 | Source: manual
- [ ] High | Due: 2026-11-25 | **Call the dentist.** | Added: 2026-11-01 | Source: manual
- [ ] High | Due: 2026-11-19 | **Too old to nag.** | Added: 2026-11-01 | Source: manual

## Financial

- [ ] High | Due: 2026-12-02 | **Pay the quarterly estimate.** | Added: 2026-11-01 | Source: manual

## Pending Review

- [ ] **"An unsorted thing."** No priority yet.
- [ ] High | Due: 2026-12-04 | **Pending review task.** | Added: 2026-12-01 | Source: manual

## Parked

- [ ] High | Due: 2026-12-04 | **Parked task.** | Added: 2026-12-01 | Source: manual

## Dropped

- [ ] High | Due: 2026-12-04 | **Dropped task.** | Added: 2026-12-01 | Source: manual

## Archive

- [ ] High | Due: 2026-12-04 | **Archived task.** | Added: 2026-12-01 | Source: manual
- [ ] {Priority} | Due: {YYYY-MM-DD or none} | {Task description} | Added: {YYYY-MM-DD} | Source: {Keep note ID or "manual"}
`

func TestParseTasks(t *testing.T) {
	got := ParseTasks(tasksFixture)
	want := []Task{
		{Title: "Watch for the Meet invite.", Priority: "Low", Due: "2026-12-06"},
		{Title: "Apply for the Verizon grant.", Priority: "High", Due: "2026-12-06"},
		{Title: "Send the deck to Doug, no bold here", Priority: "Medium", Due: "2026-12-05"},
		{Title: "Someday thing.", Priority: "Low", Due: ""},
		{Title: "Three days out.", Priority: "High", Due: "2026-12-07"},
		{Title: "Renew the car registration.", Priority: "Medium", Due: "2026-11-30"},
		{Title: "Call the dentist.", Priority: "High", Due: "2026-11-25"},
		{Title: "Too old to nag.", Priority: "High", Due: "2026-11-19"},
		{Title: "Pay the quarterly estimate.", Priority: "High", Due: "2026-12-02"},
	}
	if len(got) != len(want) {
		t.Fatalf("tasks = %d, want %d (done lines and the other sections must not count):\n%+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("task %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseTasksTitles(t *testing.T) {
	long := strings.Repeat("word ", 60)
	md := "## Business\n" +
		"- [ ] High | Due: 2026-12-04 | Call **Doug** about the **AI class** | Added: 2026-12-01 | Source: manual\n" +
		"- [ ] Low | Due: 2026-12-04 | " + long + "| Added: 2026-12-01 | Source: manual\n" +
		"- [ ] medium | Due: tomorrow | Plain text and no Added field\n" +
		"- [X] High | Due: 2026-12-04 | **Done with a capital X.** | Added: 2026-12-01 | Source: manual\n" +
		"- [ ] Urgent | Due: 2026-12-04 | **Not a known priority.** | Added: 2026-12-01 | Source: manual\n" +
		"- [ ] High | Due: 2026-12-04 | | Added: 2026-12-01 | Source: manual\n" +
		"Some prose that is not a task.\n"
	got := ParseTasks(md)
	if len(got) != 3 {
		t.Fatalf("tasks = %+v, want 3", got)
	}
	// The first bold span is the title.
	if got[0].Title != "Doug" {
		t.Errorf("bold title = %q", got[0].Title)
	}
	// With nothing bold, the title is the text before " | Added:", cut at 200.
	if n := len([]rune(got[1].Title)); n != 200 || !strings.HasPrefix(got[1].Title, "word word") || strings.Contains(got[1].Title, "Added") {
		t.Errorf("long title = %d runes: %q", n, got[1].Title)
	}
	// The priority is read in any case, and a due date that is not a date is none.
	if got[2] != (Task{Title: "Plain text and no Added field", Priority: "Medium", Due: ""}) {
		t.Errorf("plain task = %+v", got[2])
	}
}

func TestRealTasksParse(t *testing.T) {
	path := os.Getenv("TASKS_MD")
	if path == "" {
		t.Skip()
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tasks := ParseTasks(string(b))
	t.Logf("%d open tasks", len(tasks))
	st := nowState()
	st.Day = dayOf(time.Now())
	for range 5 {
		c := Now(st, time.Now(), tasks)
		t.Logf("%s | %s", c.Kind, c.Text)
		if len(c.Rows) == 0 {
			break
		}
		last := c.Rows[0][len(c.Rows[0])-1]
		tap, ok := ParseTap(last.ID)
		if !ok {
			t.Fatalf("button id %q does not parse", last.ID)
		}
		st.NowSkipped = append(st.NowSkipped, tap.Key)
	}
}

// nowState is Friday 2026-12-04 with nothing owed: no people, the workout
// answered, and no money action.
func nowState() *State {
	st := newState()
	st.Day = "2026-12-04"
	st.Workout = "no"
	return st
}

func twoPeople() []ChaseItem {
	return []ChaseItem{
		{Name: "Tammy Abernethy", Org: "Hope Women's Center", Ask: "Schedule a tour in January", Status: ChaseSent},
		{Name: "Taylor Wellman", Note: "draft re-confirmed accurate, 30 days.", Link: gmailTammy, Status: ChaseOpen},
		{Name: "Logan", Status: ChaseOpen},
	}
}

// skip puts off whatever the card shows, the way a Not now tap does.
func skip(t *testing.T, st *State, c NowCard) {
	t.Helper()
	row := c.Rows[0]
	tap, ok := ParseTap(row[len(row)-1].ID)
	if !ok || tap.Group != "now" || tap.Day != st.Day {
		t.Fatalf("the last button of %q is not Not now: %+v", c.Text, row)
	}
	st.NowSkipped = append(st.NowSkipped, tap.Key)
}

func TestNowLadderOrder(t *testing.T) {
	tasks := ParseTasks(tasksFixture)
	st := nowState()
	st.Workout = ""
	st.WorkoutPlan = "Day 1, Absolute Force, 45 minutes. Week: 0 of 3 done."
	st.Chase = twoPeople()
	st.MoneyAction = "Send the Ethos Engineers invoice."

	// Each step answers or puts off the card, and the next rung shows.
	steps := []struct {
		kind  string
		voice Voice
		text  string
	}{
		// Rung 1: due today through Sunday. The earliest date first, then
		// High before Low. Monday's task is three days out and waits.
		{NowDeadline, Claudia, "Now: Send the deck to Doug, no bold here. Due Saturday, Dec 5."},
		{NowDeadline, Claudia, "Now: Apply for the Verizon grant. Due Sunday, Dec 6."},
		{NowDeadline, Claudia, "Now: Watch for the Meet invite. Due Sunday, Dec 6."},
		// Rung 3: before 11:00 the people come before the workout.
		{NowPerson, Claudia, "Now, 2 of 3: **Taylor Wellman**, draft re-confirmed accurate, 30 days."},
		{NowPerson, Claudia, "Now, 3 of 3: **Logan**"},
		// Rung 4: the workout, before the ask.
		{NowWorkout, Arnold, "Now: train. Today is Day 1, Absolute Force, 45 minutes. Week: 0 of 3."},
		// Rung 5: money.
		{NowMoney, Newton, "Now: money. Send the Ethos Engineers invoice."},
		// Rung 6: up to 14 days late. High first, then the latest date.
		{NowOverdue, Claudia, "Now: Pay the quarterly estimate. Was due Dec 2."},
		{NowOverdue, Claudia, "Now: Call the dentist. Was due Nov 25."},
		{NowOverdue, Claudia, "Now: Renew the car registration. Was due Nov 30."},
		// Rung 7. The task 15 days late never shows.
		{NowFree, Claudia, "Nothing is owed right now. You are free."},
	}
	for i, want := range steps {
		c := Now(st, at(9, 0), tasks)
		if c.Kind != want.kind || c.Text != want.text || c.Voice() != want.voice {
			t.Fatalf("step %d:\n got %s (%s) %q\nwant %s (%s) %q", i, c.Kind, c.Voice(), c.Text, want.kind, want.voice, want.text)
		}
		switch c.Kind {
		case NowPerson:
			// A person has Sent and Skip, and no Not now.
			if len(c.Rows) != 1 || !strings.HasPrefix(c.Rows[0][0].ID, "chase:sent:") {
				t.Fatalf("person rows = %+v", c.Rows)
			}
			for _, b := range c.Rows[0] {
				if b.Label == "Not now" {
					t.Errorf("a person card has a Not now button")
				}
			}
			i, _ := st.firstOpen()
			st.Chase[i].Status = ChaseSent
		case NowFree:
			if c.Rows != nil {
				t.Errorf("the free card has buttons: %+v", c.Rows)
			}
		default:
			skip(t, st, c)
		}
	}
}

func TestNowCardButtons(t *testing.T) {
	tasks := ParseTasks(tasksFixture)

	// A task: a link to Casa and Not now.
	st := nowState()
	c := Now(st, at(9, 0), tasks)
	if len(c.Rows) != 1 || len(c.Rows[0]) != 2 {
		t.Fatalf("deadline rows = %+v", c.Rows)
	}
	open, notNow := c.Rows[0][0], c.Rows[0][1]
	if open.Label != "Open in Casa" || open.URL != "https://merlmartin.com/capture/#today" || open.ID != "" {
		t.Errorf("link button = %+v", open)
	}
	key := taskKey(Task{Title: "Send the deck to Doug, no bold here"})
	if notNow.Label != "Not now" || notNow.ID != "now:skip:"+key+":2026-12-04" || notNow.URL != "" {
		t.Errorf("Not now button = %+v", notNow)
	}
	// "t" and eight hex digits: far under Discord's 100-character id limit,
	// and the same on every read of the file.
	if len(key) != 9 || key[0] != 't' || len(notNow.ID) > 40 || key != taskKey(ParseTasks(tasksFixture)[2]) {
		t.Errorf("task key = %q, id = %q", key, notNow.ID)
	}
	if tap, ok := ParseTap(notNow.ID); !ok || tap != (Tap{Group: "now", Action: "skip", Key: key, Day: "2026-12-04"}) {
		t.Errorf("ParseTap(%q) = %+v, %v", notNow.ID, tap, ok)
	}

	// The person: the same single row the chase uses.
	st = nowState()
	st.Chase = twoPeople()
	c = Now(st, at(9, 0), nil)
	if len(c.Rows) != 1 || len(c.Rows[0]) != 3 || c.Rows[0][0].ID != "chase:sent:1:2026-12-04" || c.Rows[0][1].ID != "chase:skip:1:2026-12-04" || c.Rows[0][2].URL != gmailTammy {
		t.Errorf("person rows = %+v", c.Rows)
	}

	// The workout: the workout ask's buttons and Not now.
	st = nowState()
	st.Workout = ""
	c = Now(st, at(9, 0), nil)
	if c.Kind != NowWorkout || c.Text != "Now: train. Week: 0 of 3." || len(c.Rows) != 1 || len(c.Rows[0]) != 4 {
		t.Fatalf("workout card = %+v", c)
	}
	assertWorkoutRows(t, [][]Button{c.Rows[0][:3]})
	if b := c.Rows[0][3]; b.Label != "Not now" || b.ID != "now:skip:workout:2026-12-04" {
		t.Errorf("workout Not now = %+v", b)
	}

	// Money: the money ask's buttons and Not now. A reply to the card means
	// the same as a reply to the money ask.
	st = nowState()
	st.MoneyAction = strings.Repeat("m", 400)
	c = Now(st, at(9, 0), nil)
	if c.Kind != NowMoney || len([]rune(c.Text)) != len("Now: money. ")+300 || len(c.Rows) != 1 || len(c.Rows[0]) != 4 {
		t.Fatalf("money card = %+v", c)
	}
	r := c.Rows[0]
	if r[0].ID != "money:yes:2026-12-04" || r[1].ID != "money:no:2026-12-04" || r[2].Label != "Open tasks" || r[2].URL != tasksURL || r[3].ID != "now:skip:money:2026-12-04" {
		t.Errorf("money row = %+v", r)
	}
	if o := c.Outgoing(); o.Voice != Newton || o.Channel != ChannelCasa || o.Pending != PendingMoney || o.Text != c.Text {
		t.Errorf("money outgoing = %+v", o)
	}
	if o := Now(nowState(), at(9, 0), nil).Outgoing(); o.Voice != Claudia || o.Channel != ChannelCasa || o.Pending != "" || o.Rows != nil {
		t.Errorf("free outgoing = %+v", o)
	}
}

func TestNowWorkoutMovesAheadOfPeopleAtTheAsk(t *testing.T) {
	st := nowState()
	st.Workout = ""
	st.Chase = twoPeople()

	if c := Now(st, at(10, 59), nil); c.Kind != NowPerson {
		t.Errorf("10:59 = %s %q, want the person first", c.Kind, c.Text)
	}
	if c := Now(st, at(11, 0), nil); c.Kind != NowWorkout {
		t.Errorf("11:00 = %s %q, want the workout first", c.Kind, c.Text)
	}
	// A deadline still beats the workout after 11:00.
	if c := Now(st, at(15, 0), ParseTasks(tasksFixture)); c.Kind != NowDeadline {
		t.Errorf("15:00 with a deadline = %s %q", c.Kind, c.Text)
	}

	// In job mode the ask is after work, so the switch moves with it.
	st.Mode = Mode{Kind: ModeJob, JobStart: 8 * 60, JobEnd: 17 * 60}
	if c := Now(st, at(17, 14), nil); c.Kind != NowPerson {
		t.Errorf("job day 17:14 = %s, want the person first", c.Kind)
	}
	if c := Now(st, at(17, 15), nil); c.Kind != NowWorkout {
		t.Errorf("job day 17:15 = %s, want the workout first", c.Kind)
	}
	st.Mode = Mode{Kind: ModeFounder}

	// Not now on the workout: the person comes back, at any hour, and the
	// workout does not return below the people either.
	st.NowSkipped = []string{"workout"}
	if c := Now(st, at(15, 0), nil); c.Kind != NowPerson {
		t.Errorf("after Not now = %s, want the person", c.Kind)
	}
	st.Chase = nil
	if c := Now(st, at(15, 0), nil); c.Kind != NowFree {
		t.Errorf("after Not now with no people = %s, want free", c.Kind)
	}
}

func TestNowWorkoutConditions(t *testing.T) {
	// Answered today: no workout card.
	st := nowState()
	st.Workout = "full"
	if c := Now(st, at(12, 0), nil); c.Kind != NowFree {
		t.Errorf("answered workout = %s", c.Kind)
	}

	// Four full sessions this week is the ideal week: no fifth is offered.
	st = nowState()
	st.Workout = ""
	st.History = []DayScore{
		{Day: "2026-11-30", Workout: "full"},
		{Day: "2026-12-01", Workout: "full"},
		{Day: "2026-12-02", Workout: "full"},
	}
	if c := Now(st, at(12, 0), nil); c.Kind != NowWorkout || !strings.Contains(c.Text, "Week: 3 of 3.") {
		t.Errorf("three sessions = %s %q, want the workout", c.Kind, c.Text)
	}
	st.History = append(st.History, DayScore{Day: "2026-12-03", Workout: "full"})
	if c := Now(st, at(12, 0), nil); c.Kind != NowFree {
		t.Errorf("four sessions = %s %q, want free", c.Kind, c.Text)
	}
}

func TestNowMoneyConditions(t *testing.T) {
	st := nowState()
	if c := Now(st, at(12, 0), nil); c.Kind != NowFree {
		t.Errorf("no money action = %s", c.Kind)
	}
	st.MoneyAction = "   "
	if c := Now(st, at(12, 0), nil); c.Kind != NowFree {
		t.Errorf("blank money action = %s", c.Kind)
	}
	st.MoneyAction = "Send the invoice."
	if c := Now(st, at(12, 0), nil); c.Kind != NowMoney {
		t.Errorf("money action = %s", c.Kind)
	}
	st.Money = "yes"
	if c := Now(st, at(12, 0), nil); c.Kind != NowFree {
		t.Errorf("money answered = %s", c.Kind)
	}
}

func TestNowTaskWindowsAndTies(t *testing.T) {
	line := func(pri, due, title string) string {
		return fmt.Sprintf("- [ ] %s | Due: %s | **%s** | Added: 2026-11-01 | Source: manual\n", pri, due, title)
	}
	now := at(9, 0)

	// The deadline window is today through today plus two days.
	for due, want := range map[string]string{
		"2026-12-03": NowOverdue,
		"2026-12-04": NowDeadline,
		"2026-12-06": NowDeadline,
		"2026-12-07": NowFree,
		// The overdue window is 14 days back through yesterday.
		"2026-11-20": NowOverdue,
		"2026-11-19": NowFree,
	} {
		if c := Now(nowState(), now, ParseTasks("## Business\n"+line("Low", due, "A task"))); c.Kind != want {
			t.Errorf("due %s = %s, want %s", due, c.Kind, want)
		}
	}

	// Same date and priority: the file order decides.
	tied := ParseTasks("## Personal\n" + line("High", "2026-12-05", "First in the file") + line("High", "2026-12-05", "Second in the file"))
	if c := Now(nowState(), now, tied); c.Text != "Now: First in the file. Due Saturday, Dec 5." {
		t.Errorf("tie = %q", c.Text)
	}
	// Same date: High, then Medium, then Low.
	mixed := ParseTasks("## Personal\n" + line("Low", "2026-12-05", "Low one") + line("Medium", "2026-12-05", "Medium one") + line("High", "2026-12-05", "High one"))
	st := nowState()
	for _, want := range []string{"High one", "Medium one", "Low one"} {
		c := Now(st, now, mixed)
		if !strings.HasPrefix(c.Text, "Now: "+want+".") {
			t.Errorf("got %q, want %s", c.Text, want)
		}
		skip(t, st, c)
	}
	// Overdue: Medium before Low even when the Low one is more recent.
	late := ParseTasks("## Financial\n" + line("Low", "2026-12-03", "Low and recent") + line("Medium", "2026-11-22", "Medium and old"))
	if c := Now(nowState(), now, late); c.Text != "Now: Medium and old. Was due Nov 22." {
		t.Errorf("overdue order = %q", c.Text)
	}
	// "Today" is the Phoenix date: 11 PM Phoenix on the 4th is still the 4th.
	if c := Now(nowState(), at(23, 0), ParseTasks("## Business\n"+line("Low", "2026-12-04", "Due today"))); c.Kind != NowDeadline {
		t.Errorf("late evening = %s, want the deadline", c.Kind)
	}
	// A title that ends in a question mark keeps it.
	if c := Now(nowState(), now, ParseTasks("## Business\n"+line("Low", "2026-12-04", "Is the deck ready?"))); c.Text != "Now: Is the deck ready? Due Friday, Dec 4." {
		t.Errorf("question title = %q", c.Text)
	}
}

func TestParseTapNow(t *testing.T) {
	for _, id := range []string{"now:skip:workout:2026-12-04", "now:skip:money:2026-12-04", "now:skip:t0a1b2c3d:2026-12-04"} {
		if tap, ok := ParseTap(id); !ok || tap.Group != "now" || tap.Action != "skip" || tap.Day != "2026-12-04" || tap.Key == "" {
			t.Errorf("ParseTap(%q) = %+v, %v", id, tap, ok)
		}
	}
	for _, id := range []string{"now:skip:2026-12-04", "now:skip::2026-12-04", "now:done:workout:2026-12-04", "now:skip:other:2026-12-04", "now:skip:tXYZ:2026-12-04", "now:skip:t0a1b2c3d4e:2026-12-04"} {
		if _, ok := ParseTap(id); ok {
			t.Errorf("ParseTap(%q) matched", id)
		}
	}
}

func TestChaseRowsIsOneRowForTheFirstOpenPerson(t *testing.T) {
	st := newState()
	st.Day = "2026-12-04"
	if rows := ChaseRows(st); rows != nil {
		t.Errorf("no list = %+v", rows)
	}
	st.Chase = twoPeople()
	rows := ChaseRows(st)
	if len(rows) != 1 || len(rows[0]) != 3 {
		t.Fatalf("rows = %+v, want one row", rows)
	}
	sent, skipB, link := rows[0][0], rows[0][1], rows[0][2]
	if sent.ID != "chase:sent:1:2026-12-04" || sent.Label != "Sent: Taylor" || skipB.ID != "chase:skip:1:2026-12-04" || skipB.Label != "Skip Taylor" {
		t.Errorf("buttons = %+v", rows[0])
	}
	if link.Label != "Open in Gmail" || link.URL != gmailTammy || link.ID != "" {
		t.Errorf("link = %+v", link)
	}
	// Logan has no link: two buttons.
	st.Chase[1].Status = ChaseSkipped
	if rows := ChaseRows(st); len(rows) != 1 || len(rows[0]) != 2 || rows[0][0].ID != "chase:sent:2:2026-12-04" {
		t.Errorf("Logan's row = %+v", rows)
	}
	st.Chase[2].Status = ChaseSent
	if rows := ChaseRows(st); rows != nil {
		t.Errorf("nobody open = %+v", rows)
	}
}

func TestOnePersonReasonIsCutAt300(t *testing.T) {
	f := newFixture(t)
	long := strings.Repeat("r", 400)
	f.files.files[pathBrief] = strings.Replace(briefFixture, "draft re-confirmed accurate, 30 days.", long, 1)
	f.tickAt(8, 31)
	res := f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-04", "m1")
	next := strings.SplitN(res.Note, "\n", 2)[1]
	if want := "Next, 2 of 5: **Taylor Wellman**, " + strings.Repeat("r", 299) + "…"; next != want {
		t.Errorf("next line = %q", next)
	}
	f.tickAt(12, 30)
	if got, want := f.out.last().Text, "4 still open.\nNext: **Taylor Wellman**, "+strings.Repeat("r", 299)+"…"; got != want {
		t.Errorf("chase text = %q", got)
	}
}

func TestMorningWhenTheFirstPersonIsAlreadyHandled(t *testing.T) {
	// Tammy was reached before the morning message went out.
	f := newFixture(t)
	f.files.files[pathContacted] = "- 2026-12-04 08:10 | Tammy Abernethy | texted her\n"
	f.tickAt(8, 5)
	f.tickAt(8, 31)
	morning := f.out.last()
	if morning.Slot != SlotMorning || !strings.HasSuffix(morning.Text, "\n2 of 5: **Taylor Wellman**, draft re-confirmed accurate, 30 days.") {
		t.Fatalf("morning = %+v", morning)
	}
	if strings.Contains(morning.Text, "Tammy") || len(morning.Rows) != 1 || morning.Rows[0][0].ID != "chase:sent:1:2026-12-04" {
		t.Errorf("morning = %+v, want Taylor only", morning)
	}

	// Everyone handled before the morning message: no person and no buttons.
	g := newFixture(t)
	g.files.files[pathContacted] = "- 2026-12-04 | Tammy Abernethy\n- 2026-12-04 | Taylor Wellman\n- 2026-12-04 | Melissa Villegas Drake\n- 2026-12-04 | Logan\n- 2026-12-04 | J Solinsky\n"
	g.tickAt(8, 5)
	g.tickAt(8, 31)
	morning = g.out.last()
	if morning.Slot != SlotMorning || morning.Rows != nil || !strings.HasSuffix(morning.Text, "\nAll 5 on today's list are already answered.") {
		t.Errorf("morning with nobody open = %+v", morning)
	}
}

func TestNowCommandSendsOneCard(t *testing.T) {
	f := newFixture(t)
	f.files.files[pathTasks] = tasksFixture
	f.tickAt(8, 31)
	before := len(f.out.sent)

	f.clock = at(9, 0)
	f.svc.HandleMessage(context.Background(), In{Text: "What now?"})

	if len(f.out.sent) != before+1 {
		t.Fatalf("sent %d messages, want exactly one", len(f.out.sent)-before)
	}
	card := f.out.last()
	if card.Voice != Claudia || card.Channel != ChannelCasa || card.Text != "Now: Send the deck to Doug, no bold here. Due Saturday, Dec 5." || len(card.Rows) != 1 {
		t.Errorf("card = %+v", card)
	}
	if f.sorter.calls != 0 || f.files.files[pathInbox] != "" {
		t.Errorf("the command went to the sorter or the inbox")
	}
	if !strings.Contains(helpText, "`now`") {
		t.Errorf("help does not name the now command")
	}
}

func TestNowCommandWorksWithoutTheTasksFile(t *testing.T) {
	// No tasks.md at all: the ladder runs with no tasks.
	f := newFixture(t)
	f.tickAt(8, 31)
	f.clock = at(9, 0)
	f.svc.HandleMessage(context.Background(), In{Text: "now"})
	if got := f.out.last(); got.Text != "Now, 1 of 5: **Tammy Abernethy**, new draft, asks her to pick a Jan Tue/Wed morning for a center tour, 1 day." || len(got.Rows) != 1 {
		t.Errorf("card = %+v", got)
	}

	// GitHub is down: the reply still comes.
	f.files.files[pathTasks] = tasksFixture
	f.files.fail = true
	before := len(f.out.sent)
	f.svc.HandleMessage(context.Background(), In{Text: "next"})
	if len(f.out.sent) != before+1 || !strings.HasPrefix(f.out.last().Text, "Now, 1 of 5: **Tammy Abernethy**") {
		t.Errorf("with GitHub down, sent = %+v", f.out.sent[before:])
	}
}

func TestNotNowMovesToTheNextCard(t *testing.T) {
	f := newFixture(t)
	f.files.files[pathTasks] = tasksFixture
	f.tickAt(8, 31)
	f.clock = at(9, 0)
	f.svc.HandleMessage(context.Background(), In{Text: "now"})
	card := f.out.last()
	cardID := fmt.Sprintf("m%d", len(f.out.sent))
	notNow := card.Rows[0][1].ID

	// Yesterday's button is stale and changes nothing.
	stale := strings.Replace(notNow, "2026-12-04", "2026-12-03", 1)
	if res := f.svc.HandleButton(context.Background(), stale, "old"); res.Note != staleNote || res.Rows != nil || res.After != nil {
		t.Errorf("stale Not now = %+v", res)
	}
	if st := f.state(t); len(st.NowSkipped) != 0 {
		t.Errorf("a stale tap put something off: %v", st.NowSkipped)
	}

	before := len(f.out.sent)
	res := f.svc.HandleButton(context.Background(), notNow, cardID)
	if res.Note != "Not now. Moved to tomorrow." || res.Rows != nil || res.AskReason || res.After == nil {
		t.Fatalf("Not now = %+v, want the note, no buttons, and a follow-up", res)
	}
	if len(f.out.sent) != before {
		t.Errorf("the fresh card went out before the tap was acknowledged")
	}
	res.After(context.Background())
	if len(f.out.sent) != before+1 {
		t.Fatalf("After sent %d messages, want one fresh card", len(f.out.sent)-before)
	}
	if got := f.out.last(); got.Text != "Now: Apply for the Verizon grant. Due Sunday, Dec 6." || len(got.Rows) != 1 {
		t.Errorf("fresh card = %+v", got)
	}
	st := f.state(t)
	if len(st.NowSkipped) != 1 || st.NowSkipped[0] != taskKey(Task{Title: "Send the deck to Doug, no bold here"}) {
		t.Errorf("NowSkipped = %v", st.NowSkipped)
	}

	// A second tap on the same button (an older card) does not store the
	// key twice.
	if res := f.svc.HandleButton(context.Background(), notNow, cardID); res.After != nil {
		res.After(context.Background())
	}
	if st := f.state(t); len(st.NowSkipped) != 1 {
		t.Errorf("NowSkipped after a repeat tap = %v", st.NowSkipped)
	}

	// Typing now again does not bring the put-off task back today.
	f.svc.HandleMessage(context.Background(), In{Text: "now"})
	if got := f.out.last().Text; strings.Contains(got, "Send the deck") {
		t.Errorf("the put-off task came back: %q", got)
	}

	// Tomorrow it is back: the day roll clears the list.
	f.clock = at(9, 0, 1)
	f.svc.Tick(context.Background())
	if st := f.state(t); st.Day != "2026-12-05" || len(st.NowSkipped) != 0 {
		t.Errorf("after the day roll: day %s, NowSkipped %v", st.Day, st.NowSkipped)
	}
	f.svc.HandleMessage(context.Background(), In{Text: "now"})
	if got := f.out.last().Text; got != "Now: Send the deck to Doug, no bold here. Due Saturday, Dec 5." {
		t.Errorf("the next day = %q", got)
	}
}

func TestChaseTapOnANowCardBringsTheNextPerson(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.clock = at(9, 0)
	f.svc.HandleMessage(context.Background(), In{Text: "now"})
	card := f.out.last()
	cardID := fmt.Sprintf("m%d", len(f.out.sent))
	if !strings.HasPrefix(card.Text, "Now, 1 of 5: **Tammy Abernethy**") {
		t.Fatalf("card = %+v", card)
	}

	res := f.svc.HandleButton(context.Background(), card.Rows[0][0].ID, cardID)
	if want := "Tammy is marked sent.\nNext, 2 of 5: **Taylor Wellman**, draft re-confirmed accurate, 30 days."; res.Note != want {
		t.Errorf("note = %q", res.Note)
	}
	if len(res.Rows) != 1 || res.Rows[0][0].ID != "chase:sent:1:2026-12-04" {
		t.Errorf("rows = %+v, want Taylor's row", res.Rows)
	}
	res.After(context.Background())
	if !strings.Contains(f.files.files[pathContacted], "| Tammy Abernethy | sent, tapped Sent in Discord") {
		t.Errorf("contacted file:\n%s", f.files.files[pathContacted])
	}

	// Skip on the now card asks for the reason, like any other Skip.
	if res := f.svc.HandleButton(context.Background(), res.Rows[0][1].ID, cardID); !res.AskReason {
		t.Errorf("skip on the now card = %+v", res)
	}
}

func TestWorkoutAndMoneyTapsOnANowCard(t *testing.T) {
	f := planFixture(t)
	f.tickAt(8, 31)
	for i := range 3 {
		f.svc.HandleButton(context.Background(), fmt.Sprintf("chase:sent:%d:2026-12-04", i), "m1")
	}

	// With the people done, the workout is next, in Arnold's voice.
	f.clock = at(9, 0)
	f.svc.HandleMessage(context.Background(), In{Text: "now"})
	card := f.out.last()
	cardID := fmt.Sprintf("m%d", len(f.out.sent))
	if card.Voice != Arnold || card.Text != "Now: train. Today is Day 1, Absolute Force, 45 minutes. Week: 0 of 3." {
		t.Fatalf("workout card = %+v", card)
	}
	res := f.svc.HandleButton(context.Background(), card.Rows[0][0].ID, cardID)
	if res.Note == "" || res.Rows != nil || res.After == nil {
		t.Fatalf("Done: full on the now card = %+v", res)
	}
	res.After(context.Background())
	if st := f.state(t); st.Workout != "full" || st.Pending[cardID].Kind != PendingWorkout {
		t.Errorf("after the tap: workout %q, pending %+v", st.Workout, st.Pending[cardID])
	}
	if !strings.Contains(f.files.files[pathWorkoutLedger], "## 2026-12-04 | Day 1: Absolute Force") {
		t.Errorf("ledger:\n%s", f.files.files[pathWorkoutLedger])
	}

	// Then money, in Newton's voice. A reply to the card is the detail.
	f.svc.HandleMessage(context.Background(), In{Text: "now"})
	card = f.out.last()
	cardID = fmt.Sprintf("m%d", len(f.out.sent))
	if card.Voice != Newton || card.Text != "Now: money. Send the Ethos Engineers invoice for the 11/19 training." {
		t.Fatalf("money card = %+v", card)
	}
	if st := f.state(t); st.Pending[cardID].Kind != PendingMoney {
		t.Errorf("the money card has no pending reply: %+v", st.Pending)
	}
	f.svc.HandleMessage(context.Background(), In{Text: "Sent the Ethos invoice", ReplyTo: cardID})
	if st := f.state(t); st.Money != "yes" || f.sorter.calls != 0 {
		t.Errorf("money = %q, sorter calls = %d", st.Money, f.sorter.calls)
	}
	if !strings.Contains(f.files.files[pathMoneyLog], "| Sent the Ethos invoice") {
		t.Errorf("money log:\n%s", f.files.files[pathMoneyLog])
	}

	// Nothing is left.
	f.svc.HandleMessage(context.Background(), In{Text: "now"})
	if got := f.out.last(); got.Voice != Claudia || got.Text != "Nothing is owed right now. You are free." || got.Rows != nil {
		t.Errorf("free card = %+v", got)
	}
}

func TestNotNowOnTheWorkoutCard(t *testing.T) {
	f := planFixture(t)
	f.tickAt(8, 31)
	f.tickAt(11, 0)
	f.clock = at(11, 5)
	f.svc.HandleMessage(context.Background(), In{Text: "now"})
	card := f.out.last()
	if card.Voice != Arnold || len(card.Rows[0]) != 4 {
		t.Fatalf("after 11:00 the workout comes before the people, got %+v", card)
	}
	res := f.svc.HandleButton(context.Background(), card.Rows[0][3].ID, fmt.Sprintf("m%d", len(f.out.sent)))
	if res.Note != notNowNote || res.Rows != nil || res.After == nil {
		t.Fatalf("Not now = %+v", res)
	}
	res.After(context.Background())
	if got := f.out.last(); !strings.HasPrefix(got.Text, "Now, 1 of 3: **Tammy Abernethy**") {
		t.Errorf("fresh card = %+v", got)
	}
	// Not now is not an answer: the workout stays open for the day's count.
	if st := f.state(t); st.Workout != "" {
		t.Errorf("Not now answered the workout: %q", st.Workout)
	}
}

func TestOldStateFileLoadsWithoutNowSkipped(t *testing.T) {
	path := t.TempDir() + "/state.json"
	old := `{"day":"2026-12-04","mode":{"kind":"founder"},"chase":[{"name":"Tammy Abernethy","status":"open"}],"chase_loaded":true}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	store := StateFile{Path: path}
	st, err := store.Load()
	if err != nil || st.NowSkipped != nil {
		t.Fatalf("old state = %+v, %v", st, err)
	}
	if c := Now(st, at(9, 0), nil); c.Kind != NowPerson {
		t.Errorf("card from an old state = %+v", c)
	}
	st.NowSkipped = []string{"workout"}
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Load(); err != nil || len(got.NowSkipped) != 1 || got.NowSkipped[0] != "workout" {
		t.Errorf("reload = %+v, %v", got, err)
	}
}
