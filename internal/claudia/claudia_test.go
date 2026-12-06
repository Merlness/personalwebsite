package claudia

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"personalwebsite/internal/lifeorg"
)

// at builds a Phoenix time on Friday 2026-12-04 unless a day offset is given.
func at(hour, minute int, dayOffset ...int) time.Time {
	d := 4
	if len(dayOffset) > 0 {
		d += dayOffset[0]
	}
	return time.Date(2026, 12, d, hour, minute, 0, 0, Phoenix)
}

const briefFixture = `# Daily Brief

Date: 2026-12-04 (Friday. Written by the cloud morning run, single pass.)

## Today

1. **Tammy Abernethy** — new draft, asks her to pick a Jan Tue/Wed morning for a center tour, 1 day.
2. **Taylor Wellman** — draft re-confirmed accurate, 30 days.
3. **Melissa Villegas Drake** — draft edited (dropped a dead "tonight"), 25 days.
4. **Logan** — draft re-confirmed accurate, 17 days.
5. **J Solinsky** — draft re-confirmed accurate, 15 days.

## Questions

1. **Kevin Devlin's Monday visit.** Still send the confirmation?
`

// memFiles is an in-memory stand-in for the life-organizer repo. Like GitHub,
// it gives every file version an opaque version string and refuses a write
// that does not name the version it replaces.
type memFiles struct {
	files map[string]string
	// fail makes every read and write answer like a GitHub outage.
	fail bool
	// puts counts the writes the store accepted through PutVersion.
	puts int
	// beforeWrite, when set, runs at the start of every PutVersion, before the
	// version check. A test uses it to play another writer (the phone app, a
	// routine, another session) that commits between the bot's read and the
	// bot's write, by changing files directly.
	beforeWrite func(path string)
}

func newMemFiles() *memFiles { return &memFiles{files: map[string]string{}} }

// versionOf is the version of one file content. It is derived from the
// content, the way a git blob sha is, so a test that changes files directly
// also moves the version.
func versionOf(content string) string {
	return fmt.Sprintf("v-%x", sha256.Sum256([]byte(content)))
}

func (m *memFiles) Get(_ context.Context, path string) (string, error) {
	if m.fail {
		return "", errors.New("get " + path + ": status 503")
	}
	c, ok := m.files[path]
	if !ok {
		return "", fmt.Errorf("get %s: not found", path)
	}
	return c, nil
}

// GetVersion returns a file with its version. A missing file is not an error.
func (m *memFiles) GetVersion(_ context.Context, path string) (content, version string, err error) {
	if m.fail {
		return "", "", errors.New("get " + path + ": status 503")
	}
	c, ok := m.files[path]
	if !ok {
		return "", "", nil
	}
	return c, versionOf(c), nil
}

// PutVersion writes only when the file is still at version. An empty version
// means create: it writes only when the file does not exist.
func (m *memFiles) PutVersion(_ context.Context, path, content, version, _ string) (string, error) {
	if m.fail {
		return "", errors.New("put " + path + ": status 503")
	}
	if m.beforeWrite != nil {
		m.beforeWrite(path)
	}
	current := ""
	if existing, ok := m.files[path]; ok {
		current = versionOf(existing)
	}
	if version != current {
		return "", fmt.Errorf("put %s: %w", path, lifeorg.ErrConflict)
	}
	m.puts++
	m.files[path] = content
	return versionOf(content), nil
}

func (m *memFiles) List(_ context.Context, dir string) ([]string, error) {
	var out []string
	for p := range m.files {
		if strings.HasPrefix(p, dir+"/") {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("list " + dir + ": status 404")
	}
	return out, nil
}

type fakeSender struct {
	sent []Outgoing
	fail bool
}

func (f *fakeSender) Send(_ context.Context, o Outgoing, _ Soul) (string, error) {
	if f.fail {
		return "", errors.New("discord down")
	}
	f.sent = append(f.sent, o)
	return fmt.Sprintf("m%d", len(f.sent)), nil
}

func (f *fakeSender) last() Outgoing { return f.sent[len(f.sent)-1] }

type fakeSorter struct {
	route Route
	err   error
	calls int
}

func (f *fakeSorter) Sort(context.Context, string, []Image) (Route, error) {
	f.calls++
	return f.route, f.err
}

type fixture struct {
	svc    *Service
	files  *memFiles
	out    *fakeSender
	sorter *fakeSorter
	clock  time.Time
}

// newFixture starts the day after the 7:15 motivation message, so the tests
// of the rest of the day count only their own messages.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := newBareFixture(t)
	f.tickAt(7, 15)
	f.out.sent = nil
	f.clock = at(7, 30)
	return f
}

// newBareFixture starts the day with nothing sent yet.
func newBareFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{files: newMemFiles(), out: &fakeSender{}, sorter: &fakeSorter{}, clock: at(7, 30)}
	f.files.files[pathBrief] = briefFixture
	f.svc = &Service{
		Files:  f.files,
		Store:  &MemoryStore{},
		Out:    f.out,
		Sorter: f.sorter,
		Now:    func() time.Time { return f.clock },
	}
	return f
}

func (f *fixture) tickAt(hour, minute int) {
	f.clock = at(hour, minute)
	f.svc.Tick(context.Background())
}

func (f *fixture) state(t *testing.T) *State {
	t.Helper()
	st, err := f.svc.Store.Load()
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestParseBrief(t *testing.T) {
	b := ParseBrief(briefFixture)
	date, people := b.Date, b.People
	if date != "2026-12-04" {
		t.Fatalf("date = %q", date)
	}
	if len(people) != 5 {
		t.Fatalf("people = %d, want 5 (the Questions list must not leak in)", len(people))
	}
	if people[0].Name != "Tammy Abernethy" || !strings.HasPrefix(people[0].Note, "new draft") {
		t.Errorf("first = %+v", people[0])
	}
	if people[3].Name != "Logan" {
		t.Errorf("fourth = %+v", people[3])
	}
}

func TestParseCommand(t *testing.T) {
	now := at(13, 0)
	tests := []struct {
		in   string
		kind string
	}{
		{"hard week", CmdHardOn},
		{"Hard week.", CmdHardOn},
		{"end hard week", CmdHardOff},
		{"founder mode", CmdFounder},
		{"score", CmdScore},
		{"wake", CmdWake},
		{"now", CmdNow},
		{"Now.", CmdNow},
		{"next", CmdNow},
		{"what now", CmdNow},
		{"What now?", CmdNow},
		{"whats next", CmdNow},
		{"what's next", CmdNow},
		{"What’s next?", CmdNow},
	}
	for _, tt := range tests {
		got, ok := ParseCommand(tt.in, now)
		if !ok || got.Kind != tt.kind {
			t.Errorf("ParseCommand(%q) = %+v, %v", tt.in, got, ok)
		}
	}

	job, ok := ParseCommand("job mode 8 to 5", now)
	if !ok || job.Start != 8*60 || job.End != 17*60 {
		t.Errorf("job mode 8 to 5 = %+v, %v", job, ok)
	}
	job, ok = ParseCommand("job mode 9:30am - 6pm", now)
	if !ok || job.Start != 9*60+30 || job.End != 18*60 {
		t.Errorf("job mode 9:30am - 6pm = %+v, %v", job, ok)
	}

	q, ok := ParseCommand("quiet 2h", now)
	if !ok || !q.Until.Equal(now.Add(2*time.Hour)) {
		t.Errorf("quiet 2h = %+v, %v", q, ok)
	}
	// Said at 1 PM, "until 3" is 3 PM today.
	q, ok = ParseCommand("quiet until 3", now)
	if !ok || !q.Until.Equal(at(15, 0)) {
		t.Errorf("quiet until 3 = %v, %v", q.Until, ok)
	}

	for _, s := range []string{"I had a hard week at work", "quiet", "job mode", "met Tammy today", "now what do I tell Tammy", "next week I call Logan"} {
		if _, ok := ParseCommand(s, now); ok {
			t.Errorf("ParseCommand(%q) matched, want a normal message", s)
		}
	}
}

func TestSlotsJobModeKeepsWorkHoursClear(t *testing.T) {
	m := Mode{Kind: ModeJob, JobStart: 8 * 60, JobEnd: 17 * 60}
	slots := Slots(m)
	for _, s := range slots {
		if s.At >= m.JobStart && s.At < m.JobEnd {
			t.Errorf("slot %s at %d lands inside work hours", s.ID, s.At)
		}
		if s.At < dayStart || s.At >= dayEnd {
			t.Errorf("slot %s at %d is outside the day", s.ID, s.At)
		}
	}
	if slots[0].ID != SlotMotivation || slots[0].At != 7*60+15 {
		t.Errorf("motivation = %+v, want 7:15", slots[0])
	}
	if slots[1].ID != SlotMorning || slots[1].At != 7*60+15 {
		t.Errorf("morning = %+v, want 7:15", slots[1])
	}
	if slots[len(slots)-1].ID != SlotNight {
		t.Errorf("last slot = %+v, want night", slots[len(slots)-1])
	}
	if len(Slots(Mode{Kind: ModeFounder})) != 8 {
		t.Errorf("founder day should hold eight messages")
	}
	// A job that starts before 8 keeps the motivation before work too.
	early := Mode{Kind: ModeJob, JobStart: 7*60 + 30, JobEnd: 16 * 60}
	if s := Slots(early)[0]; s.ID != SlotMotivation || s.At >= early.JobStart {
		t.Errorf("motivation with a 7:30 job = %+v, want before work", s)
	}
}

func TestDayFlow(t *testing.T) {
	f := newFixture(t)

	f.tickAt(7, 30)
	if len(f.out.sent) != 0 {
		t.Fatalf("sent %d messages before the morning slot", len(f.out.sent))
	}

	f.tickAt(8, 31)
	if len(f.out.sent) != 1 {
		t.Fatalf("morning: sent %d, want 1", len(f.out.sent))
	}
	morning := f.out.last()
	if morning.Voice != Claudia || len(morning.Rows) != 1 {
		t.Fatalf("morning = %+v, want one row for one person", morning)
	}
	wantMorning := fallback["morning"] + "\n1 of 5: **Tammy Abernethy**, new draft, asks her to pick a Jan Tue/Wed morning for a center tour, 1 day."
	if morning.Text != wantMorning {
		t.Errorf("morning text:\n got %q\nwant %q", morning.Text, wantMorning)
	}
	for _, other := range []string{"Taylor", "Melissa", "Logan", "Solinsky"} {
		if strings.Contains(morning.Text, other) {
			t.Errorf("the morning message names %s; it must show one person only:\n%s", other, morning.Text)
		}
	}
	if morning.Rows[0][0].ID != "chase:sent:0:2026-12-04" || morning.Rows[0][1].ID != "chase:skip:0:2026-12-04" {
		t.Errorf("first row = %+v", morning.Rows[0])
	}

	// The same tick again sends nothing: a slot fires once.
	f.tickAt(8, 32)
	if len(f.out.sent) != 1 {
		t.Fatalf("morning fired twice")
	}

	// Sent on Tammy, Skip with a reason on Logan.
	// The note keeps the sent line and adds the next person; the buttons
	// become that person's single row.
	res := f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-04", "m1")
	if want := "Tammy is marked sent.\nNext, 2 of 5: **Taylor Wellman**, draft re-confirmed accurate, 30 days."; res.Note != want {
		t.Fatalf("sent note:\n got %q\nwant %q", res.Note, want)
	}
	if len(res.Rows) != 1 || res.Rows[0][0].ID != "chase:sent:1:2026-12-04" {
		t.Fatalf("rows after the sent tap = %+v, want Taylor's row only", res.Rows)
	}
	if res := f.svc.HandleButton(context.Background(), "chase:skip:3:2026-12-04", "m1"); !res.AskReason {
		t.Fatalf("skip tap should ask for a reason, got %+v", res)
	}
	res = f.svc.HandleSkip(context.Background(), "chase:skip:3:2026-12-04", "he already called me")
	// Logan was skipped out of order (a button on an older message), so the
	// next person is still Taylor.
	if want := "Logan is skipped. Reason: he already called me\nNext, 2 of 5: **Taylor Wellman**, draft re-confirmed accurate, 30 days."; res.Note != want {
		t.Fatalf("skip note:\n got %q\nwant %q", res.Note, want)
	}
	if len(res.Rows) != 1 || res.Rows[0][1].ID != "chase:skip:1:2026-12-04" {
		t.Fatalf("rows after the skip = %+v, want Taylor's row only", res.Rows)
	}
	// A second tap on an answered name changes nothing, and the message
	// moves on to the person who is next.
	res = f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-04", "m1")
	if !strings.Contains(res.Note, "already answered") || !strings.Contains(res.Note, "\nNext, 2 of 5: **Taylor Wellman**") || len(res.Rows) != 1 {
		t.Errorf("repeat tap = %+v", res)
	}
	if res := f.svc.HandleButton(context.Background(), "chase:skip:3:2026-12-04", "m1"); res.AskReason || !strings.Contains(res.Note, "Logan is already answered.\nNext, 2 of 5: **Taylor Wellman**") || len(res.Rows) != 1 {
		t.Errorf("repeat skip tap = %+v", res)
	}

	f.tickAt(11, 0)
	if got := f.out.last(); got.Voice != Arnold || len(got.Rows) != 1 || len(got.Rows[0]) != 3 {
		t.Fatalf("workout ask = %+v", got)
	}
	workoutMsg := fmt.Sprintf("m%d", len(f.out.sent))
	res = f.svc.HandleButton(context.Background(), "workout:full:2026-12-04", workoutMsg)
	if res.After == nil {
		t.Fatal("a full-session tap should write the ledger after the ack")
	}
	res.After(context.Background())
	ledger := f.files.files[pathWorkoutLedger]
	if !strings.Contains(ledger, "## 2026-12-04 | Workout\n") || strings.Contains(ledger, "Pain") {
		t.Errorf("the ledger entry must record attendance only, got:\n%s", ledger)
	}
	// His reply to that message carries the numbers and skips the sorter.
	f.svc.HandleMessage(context.Background(), In{Text: "chest press 130 x 10, hip 2/10", ReplyTo: workoutMsg})
	if f.sorter.calls != 0 {
		t.Errorf("a reply to the workout message should not call the sorter")
	}
	if !strings.Contains(f.files.files[pathWorkoutCapture], "chest press 130 x 10") {
		t.Errorf("numbers not filed:\n%s", f.files.files[pathWorkoutCapture])
	}

	f.tickAt(12, 30)
	chase := f.out.last()
	if chase.Voice != Claudia || len(chase.Rows) != 1 || chase.Rows[0][0].ID != "chase:sent:1:2026-12-04" {
		t.Fatalf("chase-1 = %+v, want Taylor's row only", chase)
	}
	if want := "3 still open.\nNext: **Taylor Wellman**, draft re-confirmed accurate, 30 days."; chase.Text != want {
		t.Errorf("chase-1 text:\n got %q\nwant %q", chase.Text, want)
	}
	for _, other := range []string{"Tammy", "Logan", "Melissa", "Solinsky"} {
		if strings.Contains(chase.Text, other) {
			t.Errorf("chase-1 names %s; it must show the next person only: %q", other, chase.Text)
		}
	}

	// The 7 PM workout check is skipped, because he already answered.
	before := len(f.out.sent)
	f.tickAt(19, 0)
	for _, o := range f.out.sent[before:] {
		if o.Voice == Arnold {
			t.Errorf("workout check sent after the workout was answered: %+v", o)
		}
	}

	f.tickAt(20, 30)
	var night, scoreCopy, friday *Outgoing
	for i := range f.out.sent {
		o := &f.out.sent[i]
		switch {
		case o.Slot == SlotNight:
			night = o
		case o.Channel == ChannelScore && strings.HasPrefix(o.Text, "**Friday page**"):
			friday = o
		case o.Channel == ChannelScore:
			scoreCopy = o
		}
	}
	if night == nil || scoreCopy == nil || friday == nil {
		t.Fatalf("night=%v scoreCopy=%v friday=%v (2026-12-04 is a Friday)", night != nil, scoreCopy != nil, friday != nil)
	}
	if !strings.Contains(night.Text, "People: 1 of 5 sent, 1 skipped, 3 open") || !strings.Contains(night.Text, "Workout: full session. Week: 1 of 3.") {
		t.Errorf("night score = %q", night.Text)
	}

	// Nothing goes out in quiet hours.
	before = len(f.out.sent)
	f.tickAt(21, 30)
	f.tickAt(23, 59)
	if len(f.out.sent) != before {
		t.Errorf("sent %d messages in quiet hours", len(f.out.sent)-before)
	}

	// The next day closes this one into the score file.
	f.clock = at(0, 1, 1)
	f.svc.Tick(context.Background())
	score := f.files.files[pathScore]
	if !strings.Contains(score, "- 2026-12-04 | people 1/5 sent, 1 skipped | workout full | money no answer | lines no | normal") {
		t.Errorf("score file:\n%s", score)
	}
	if st := f.state(t); st.Day != "2026-12-05" || len(st.Chase) != 0 || st.Workout != "" || len(st.History) != 1 {
		t.Errorf("state after roll = %+v", st)
	}
}

func TestMorningWaitsForTheBriefThenGoesWithoutIt(t *testing.T) {
	f := newFixture(t)
	f.files.files[pathBrief] = strings.Replace(briefFixture, "2026-12-04", "2026-12-03", 1)

	f.tickAt(8, 31)
	if len(f.out.sent) != 0 {
		t.Fatalf("morning went out before today's brief arrived")
	}
	f.tickAt(9, 16)
	if len(f.out.sent) != 1 || len(f.out.last().Rows) != 0 {
		t.Fatalf("want one morning message with no list, got %+v", f.out.sent)
	}
	// With no list there is no chase.
	f.tickAt(12, 30)
	for _, o := range f.out.sent {
		if o.Slot == SlotChase1 {
			t.Errorf("chase sent with an empty list")
		}
	}
}

func TestStaleButtonsAreRejected(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	res := f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-03", "old")
	if res.Note != staleNote || res.Rows != nil {
		t.Errorf("yesterday's button = %+v", res)
	}
	if st := f.state(t); st.Chase[0].Status != ChaseOpen {
		t.Errorf("a stale tap changed today's list")
	}
}

func TestAllDoneIsSaidOnce(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	before := len(f.out.sent)
	for i := range 5 {
		res := f.svc.HandleButton(context.Background(), fmt.Sprintf("chase:sent:%d:2026-12-04", i), "m1")
		if res.After != nil {
			res.After(context.Background())
		}
		switch {
		case i < 4 && (len(res.Rows) != 1 || !strings.Contains(res.Note, fmt.Sprintf("\nNext, %d of 5: **", i+2))):
			t.Errorf("tap %d = %+v, want the next person and one row", i, res)
		case i == 4 && (len(res.Rows) != 0 || strings.Contains(res.Note, "Next")):
			t.Errorf("the last tap = %+v, want no next person and no buttons", res)
		}
	}
	var allDone int
	for _, o := range f.out.sent[before:] {
		if o.Text == fallback["all-done"] {
			allDone++
		}
	}
	if allDone != 1 {
		t.Fatalf("all-done fired %d times, want 1", allDone)
	}
	// Every later chase slot stays silent.
	before = len(f.out.sent)
	f.tickAt(12, 30)
	f.tickAt(18, 30)
	for _, o := range f.out.sent[before:] {
		if strings.HasPrefix(o.Slot, "chase") {
			t.Errorf("chase sent with nobody open")
		}
	}
}

func TestHardWeekUsesGentleLinesAndEnds(t *testing.T) {
	f := newFixture(t)
	f.files.files[dirSouls+"/claudia.md"] = "---\nname: Doña Claudia\n---\n## Lines\n### chase-1\n- NORMAL {names}\n### hard-chase-1\n- GENTLE {names}\n"
	f.tickAt(8, 31)
	f.clock = at(9, 0)
	f.svc.HandleMessage(context.Background(), In{Text: "hard week"})
	if st := f.state(t); st.Mode.HardUntil != "2026-12-10" {
		t.Fatalf("hard until = %q, want seven days counting today", st.Mode.HardUntil)
	}
	f.tickAt(12, 30)
	if got := f.out.last().Text; !strings.HasPrefix(got, "GENTLE ") {
		t.Errorf("chase in a hard week = %q", got)
	}
	// Day eight is normal again.
	f.clock = at(9, 0, 7)
	f.svc.Tick(context.Background())
	if st := f.state(t); st.Mode.HardUntil != "" {
		t.Errorf("hard week did not end: %+v", st.Mode)
	}
}

func TestQuietHoldsThenDropsStaleSlots(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.clock = at(10, 45)
	f.svc.HandleMessage(context.Background(), In{Text: "quiet until 1"})
	before := len(f.out.sent)

	f.tickAt(11, 0)
	f.tickAt(12, 30)
	if len(f.out.sent) != before {
		t.Fatalf("sent during quiet")
	}
	// At 1:05 PM the workout ask (11:00) is past its window and is dropped;
	// the 12:30 chase is still inside its window and goes out.
	f.tickAt(13, 5)
	var gotChase, gotWorkout bool
	for _, o := range f.out.sent[before:] {
		gotChase = gotChase || o.Slot == SlotChase1
		gotWorkout = gotWorkout || o.Slot == SlotWorkoutAsk
	}
	if !gotChase || gotWorkout {
		t.Errorf("after quiet: chase=%v workoutAsk=%v, want true/false", gotChase, gotWorkout)
	}
}

func TestSortAndFilePerson(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.clock = at(14, 5)
	f.sorter.route = Route{Kind: KindPerson, Person: "Tammy", FollowUp: "send her the tour dates"}

	f.svc.HandleMessage(context.Background(), In{Text: "Met Tammy for coffee.\nShe wants a tour in January."})

	// "Tammy" resolves through today's list to her full name.
	file := f.files.files["people/tammy-abernethy.md"]
	if !strings.Contains(file, "name: Tammy Abernethy") || !strings.Contains(file, "## Log\n- 2026-12-04 (Discord) Met Tammy for coffee. She wants a tour in January.") {
		t.Fatalf("person file:\n%s", file)
	}
	if !strings.Contains(f.files.files[pathInbox], "Raw: Follow up with Tammy Abernethy: send her the tour dates") {
		t.Errorf("follow-up not in inbox:\n%s", f.files.files[pathInbox])
	}

	// A second note appends under the same Log, and does not recreate the file.
	f.sorter.route = Route{Kind: KindPerson, Person: "Tammy Abernethy"}
	f.svc.HandleMessage(context.Background(), In{Text: "She confirmed Jan 12."})
	file = f.files.files["people/tammy-abernethy.md"]
	if strings.Count(file, "# Tammy Abernethy") != 1 || !strings.HasSuffix(file, "- 2026-12-04 (Discord) She confirmed Jan 12.\n") {
		t.Errorf("second note:\n%s", file)
	}
}

func TestAmbiguousFirstNameGoesToInbox(t *testing.T) {
	f := newFixture(t)
	f.files.files["people/melissa-lamson.md"] = NewPersonFile("Melissa Lamson", "2026-12-01")
	f.tickAt(8, 31) // today's list has Melissa Villegas Drake
	f.sorter.route = Route{Kind: KindPerson, Person: "Melissa"}

	f.svc.HandleMessage(context.Background(), In{Text: "Melissa said yes"})

	if !strings.Contains(f.files.files[pathInbox], "Raw: Melissa said yes") {
		t.Errorf("an ambiguous name must land in the inbox, not in a guess")
	}
	if strings.Contains(f.files.files["people/melissa-lamson.md"], "said yes") {
		t.Errorf("note was filed to a guessed person")
	}
	if _, ok := f.files.files["people/melissa.md"]; ok {
		t.Errorf("a third Melissa file was created")
	}
}

func TestScreenshotTextIsStoredWithTheNote(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.sorter.route = Route{Kind: KindPerson, Person: "Jesse Huston", Text: "Jesse: can you do the 18th at noon?"}

	f.svc.HandleMessage(context.Background(), In{Text: "from LinkedIn", Images: []Image{{MediaType: "image/png", Data: []byte{1}}}})

	file := f.files.files["people/jesse-huston.md"]
	if !strings.Contains(file, "from LinkedIn [from screenshot: Jesse: can you do the 18th at noon?]") {
		t.Errorf("person file:\n%s", file)
	}
}

func TestSorterFailureKeepsTheWords(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.sorter.err = errors.New("api down")

	f.svc.HandleMessage(context.Background(), In{Text: "buy eggs", Images: []Image{{MediaType: "image/png", Data: []byte{1}}}})

	if got := f.files.files[pathInbox]; !strings.Contains(got, "Raw: buy eggs [1 image(s) attached in Discord, not read]") {
		t.Errorf("inbox:\n%s", got)
	}
}

func TestGitHubOutageParksThenFiles(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.sorter.route = Route{Kind: KindCapture}
	f.files.fail = true

	f.svc.HandleMessage(context.Background(), In{Text: "call the landlord Friday"})

	if st := f.state(t); len(st.Unsaved) != 1 {
		t.Fatalf("unsaved = %v, want the capture parked", st.Unsaved)
	}
	f.files.fail = false
	f.tickAt(8, 33)
	if !strings.Contains(f.files.files[pathInbox], "Raw: call the landlord Friday") {
		t.Errorf("parked capture was not filed after GitHub came back")
	}
	if st := f.state(t); len(st.Unsaved) != 0 {
		t.Errorf("unsaved not cleared: %v", st.Unsaved)
	}
}

func TestBudgetCapStopsModelCalls(t *testing.T) {
	f := newFixture(t)
	f.svc.MaxCalls = 2
	f.tickAt(8, 31)
	f.sorter.route = Route{Kind: KindFood}
	for range 3 {
		f.svc.HandleMessage(context.Background(), In{Text: "chicken and rice"})
	}
	if f.sorter.calls != 2 {
		t.Errorf("sorter calls = %d, want 2", f.sorter.calls)
	}
	if !strings.Contains(f.files.files[pathInbox], "Raw: chicken and rice") {
		t.Errorf("the message past the cap should land in the inbox")
	}
}

func TestMoneyReply(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.tickAt(16, 15)
	ask := fmt.Sprintf("m%d", len(f.out.sent))
	if f.out.last().Voice != Newton {
		t.Fatalf("money ask = %+v", f.out.last())
	}
	f.svc.HandleMessage(context.Background(), In{Text: "Sent the Ethos invoice", ReplyTo: ask})
	if st := f.state(t); st.Money != "yes" {
		t.Errorf("money = %q", st.Money)
	}
	if !strings.Contains(f.files.files[pathMoneyLog], "| Sent the Ethos invoice") {
		t.Errorf("money log:\n%s", f.files.files[pathMoneyLog])
	}
}

func TestUnsentMessageRetries(t *testing.T) {
	f := newFixture(t)
	f.out.fail = true
	f.tickAt(8, 31)
	f.out.fail = false
	f.tickAt(8, 32)
	if len(f.out.sent) != 1 || f.out.sent[0].Slot != SlotMorning {
		t.Errorf("the morning message should go out once Discord is back, got %+v", f.out.sent)
	}
}

func TestInsertUnderUnprocessed(t *testing.T) {
	got := InsertUnderUnprocessed("# Inbox\n\n## Unprocessed\n\n- [ ] old\n\n## Processed\n", "- [ ] new")
	want := "# Inbox\n\n## Unprocessed\n\n- [ ] new\n\n- [ ] old\n\n## Processed\n"
	if got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
	got = InsertUnderUnprocessed("# Inbox\n", "- [ ] new")
	if got != "# Inbox\n\n## Unprocessed\n\n- [ ] new\n" {
		t.Errorf("no section: %q", got)
	}
}

func TestBuildEntryMatchesThePhoneAppFormat(t *testing.T) {
	got := BuildEntry("Buy eggs,\nand call Mom!", at(9, 5))
	want := "- [ ] id: 20261204-090500-buy-eggs-and | Captured: 2026-12-04 09:05 | Source: discord | Raw: Buy eggs, and call Mom!"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestSlugAndAppendLog(t *testing.T) {
	for in, want := range map[string]string{
		"Tammy Abernethy":    "tammy-abernethy",
		"  J  Solinsky ":     "j-solinsky",
		"Doña Peña-Ruiz":     "dona-pena-ruiz",
		"O'Brien, Sean":      "obrien-sean",
		"../../etc/passwd":   "etcpasswd",
		"Monica May-Dunn":    "monica-may-dunn",
		"":                   "",
		"people/_index":      "people-index",
		"Anthony  Navarrete": "anthony-navarrete",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}

	doc := "# X\n\n## Log\n- one\n\n## Later\ntext\n"
	got := AppendLog(doc, "- two")
	if got != "# X\n\n## Log\n- one\n- two\n\n## Later\ntext\n" {
		t.Errorf("AppendLog kept sections wrong:\n%q", got)
	}
	if got := AppendLog("# X\n", "- one"); got != "# X\n\n## Log\n- one\n" {
		t.Errorf("AppendLog without a section: %q", got)
	}
}

func TestSoulLinesRotate(t *testing.T) {
	soul := ParseSoul("---\nname: Doña Claudia\navatar: https://example.com/a.png\n---\n# Doña Claudia\n\n## Who she is\n- not a line\n\n## Lines\n\n### sent\n- A {name}\n- B {name}\n\n## Notes\n- also not a line\n")
	if soul.Name != "Doña Claudia" || soul.Avatar != "https://example.com/a.png" {
		t.Fatalf("soul = %+v", soul)
	}
	if len(soul.Lines["sent"]) != 2 {
		t.Fatalf("lines = %v", soul.Lines)
	}
	book := Book{Claudia: soul}
	st := newState()
	vars := map[string]string{"name": "Tammy"}
	a, b, c := book.Line(st, Claudia, "sent", vars), book.Line(st, Claudia, "sent", vars), book.Line(st, Claudia, "sent", vars)
	if a != "A Tammy" || b != "B Tammy" || c != "A Tammy" {
		t.Errorf("rotation = %q, %q, %q", a, b, c)
	}
	// A kind the file does not have falls back to the plain built-in line.
	if got := book.Line(st, Arnold, "workout-ask", nil); got != fallback["workout-ask"] {
		t.Errorf("fallback = %q", got)
	}
}

func TestStreakAndWeek(t *testing.T) {
	st := newState()
	st.Day = "2026-12-04" // Friday
	st.History = []DayScore{
		{Day: "2026-11-29", Total: 5, Sent: 5, Workout: "full"}, // Sunday, last week
		{Day: "2026-11-30", Total: 5, Sent: 3, Workout: "full"},
		{Day: "2026-12-01", Total: 5, Sent: 1},
		{Day: "2026-12-02", Total: 5, Sent: 4, Workout: "short"}, // old rule: does not count
		{Day: "2026-12-03", Total: 2, Sent: 2, Workout: "no"},
	}
	if got := WeekWorkouts(st); got != 1 {
		t.Errorf("week workouts = %d, want 1 (Sunday belongs to last week, short does not count)", got)
	}
	// Today is not good yet, so the streak is the run that ended yesterday.
	if got := Streak(st); got != 2 {
		t.Errorf("streak = %d, want 2", got)
	}
	st.Chase = []ChaseItem{{Name: "A", Status: ChaseSent}, {Name: "B", Status: ChaseSent}, {Name: "C", Status: ChaseSent}}
	if got := Streak(st); got != 3 {
		t.Errorf("streak with a good today = %d, want 3", got)
	}
	if page := WeekPage(st); !strings.Contains(page, "Week of 2026-11-30, 5 days counted.") || !strings.Contains(page, "Workouts: 1 of 3.") {
		t.Errorf("week page:\n%s", page)
	}
}

func TestStateFileRoundTrip(t *testing.T) {
	store := StateFile{Path: t.TempDir() + "/state.json"}
	st, err := store.Load()
	if err != nil || st.Mode.Kind != ModeFounder {
		t.Fatalf("first load = %+v, %v", st, err)
	}
	st.Day, st.Workout = "2026-12-04", "full"
	st.Pending["m1"] = Pending{Kind: PendingNight, Day: st.Day}
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil || got.Workout != "full" || got.Pending["m1"].Kind != PendingNight {
		t.Errorf("reload = %+v, %v", got, err)
	}
}
