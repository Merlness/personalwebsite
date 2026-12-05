package claudia

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Button is one tappable answer under a message.
type Button struct {
	ID    string
	Label string
	// URL makes this a link button: it opens the URL and sends no tap.
	URL string
	// Style is "primary", "success", "secondary", or "danger".
	Style string
}

// Outgoing is one message a voice sends.
type Outgoing struct {
	Voice Voice
	// Channel is "casa" (the one door) or "score" (the quiet record).
	Channel string
	Text    string
	Rows    [][]Button
	// Pending, when set, is what a reply to this message means.
	Pending string
	// Slot is the schedule slot that produced the message, empty for replies.
	Slot string
}

const (
	ChannelCasa  = "casa"
	ChannelScore = "score"
)

// The day runs from 7 AM to 9 PM Phoenix time. Nothing is sent outside it.
const (
	dayStart = 7 * 60
	dayEnd   = 21 * 60
	// A slot the bot could not send on time (quiet, restart) still goes out
	// inside this window. After it, the slot is dropped: a stale nag is noise.
	slotGrace = 90
	// briefWait is how long the morning message waits for today's brief.
	briefWait = 45
	// jobChaseQuota is how many people the list holds in job mode.
	jobChaseQuota = 3
)

type Slot struct {
	ID string
	At int // minutes after midnight, Phoenix
}

const (
	SlotMotivation   = "motivation"
	SlotMorning      = "morning"
	SlotWorkoutAsk   = "workout-ask"
	SlotChase1       = "chase-1"
	SlotMoneyAsk     = "money-ask"
	SlotChase3       = "chase-3"
	SlotWorkoutCheck = "workout-check"
	SlotNight        = "night"
)

// motivationAt is Arnold's daily motivation, just after quiet hours end.
const motivationAt = 7*60 + 15

// Slots is the day's schedule: eight messages at most, Arnold's 7:15
// motivation first, with two chases on the list (12:30 and 18:30), not
// three. In job mode nothing lands inside work hours; the afternoon messages
// move to after work.
func Slots(m Mode) []Slot {
	if m.Kind != ModeJob {
		return []Slot{
			{SlotMotivation, motivationAt},
			{SlotMorning, 8*60 + 30},
			{SlotWorkoutAsk, 11 * 60},
			{SlotChase1, 12*60 + 30},
			{SlotMoneyAsk, 16*60 + 15},
			{SlotChase3, 18*60 + 30},
			{SlotWorkoutCheck, 19 * 60},
			{SlotNight, 20*60 + 30},
		}
	}
	morning := 8*60 + 30
	if morning >= m.JobStart-45 {
		morning = max(dayStart, m.JobStart-45)
	}
	candidates := []Slot{
		// A job that starts before 8 pulls the morning message earlier; the
		// motivation never comes after it.
		{SlotMotivation, min(motivationAt, morning)},
		{SlotMorning, morning},
		{SlotWorkoutAsk, m.JobEnd + 15},
		{SlotChase1, m.JobEnd + 45},
		{SlotMoneyAsk, m.JobEnd + 75},
		{SlotChase3, max(m.JobEnd+120, 18*60+30)},
		{SlotWorkoutCheck, max(m.JobEnd+150, 19*60+15)},
	}
	var out []Slot
	for _, s := range candidates {
		// Leave the last 15 minutes before the night count clear.
		if s.At <= 20*60+15 {
			out = append(out, s)
		}
	}
	return append(out, Slot{SlotNight, 20*60 + 30})
}

func minutesOf(t time.Time) int {
	l := t.In(Phoenix)
	return l.Hour()*60 + l.Minute()
}

func dayOf(t time.Time) string {
	return t.In(Phoenix).Format(dayLayout)
}

// RollDay moves the state to a new Phoenix day. It returns the finished day's
// score when one was closed, so the caller can write it to the record.
func RollDay(st *State, now time.Time) (closed DayScore, rolled bool) {
	today := dayOf(now)
	if st.Day == today {
		return DayScore{}, false
	}
	if st.Day != "" {
		closed, rolled = st.today(), true
		st.History = append(st.History, closed)
		if len(st.History) > 90 {
			st.History = st.History[len(st.History)-90:]
		}
	}
	st.Day = today
	st.Chase, st.ChaseLoaded, st.BriefTried, st.AllDoneSaid = nil, false, time.Time{}, false
	st.ContactedRead, st.Enriched = time.Time{}, false
	st.Workout, st.Money, st.Lines = "", "", false
	st.WorkoutPlan, st.MoneyAction = "", ""
	st.NowSkipped = nil
	st.Fired = map[string]time.Time{}
	st.Pending = map[string]Pending{}
	st.Calls = 0
	if st.Mode.HardUntil != "" && today > st.Mode.HardUntil {
		st.Mode.HardUntil = ""
	}
	return closed, rolled
}

// SetChase loads the day's people. Job mode keeps the first three.
func SetChase(st *State, people []Person) {
	if st.Mode.Kind == ModeJob && len(people) > jobChaseQuota {
		people = people[:jobChaseQuota]
	}
	st.Chase = st.Chase[:0]
	for _, p := range people {
		st.Chase = append(st.Chase, ChaseItem{Name: p.Name, Note: p.Note, Link: p.Link, Status: ChaseOpen})
	}
	st.ChaseLoaded = true
}

func quietNow(st *State, now time.Time) bool {
	m := minutesOf(now)
	if m < dayStart || m >= dayEnd {
		return true
	}
	return now.Before(st.QuietUntil)
}

// Due returns the messages that should go out now and marks their slots as
// fired. It is a pure function of the clock and the state. why holds Merl's
// own lines from assistant/why.md, empty when the file is missing.
func Due(st *State, now time.Time, book Book, why []string) []Outgoing {
	if quietNow(st, now) {
		return nil
	}
	m := minutesOf(now)
	var out []Outgoing
	for _, s := range Slots(st.Mode) {
		if _, done := st.Fired[s.ID]; done || m < s.At {
			continue
		}
		// The morning message carries the day's people, so it waits for the
		// morning run's brief. After the wait it goes out without a list.
		if s.ID == SlotMorning && !st.ChaseLoaded && m < s.At+briefWait {
			continue
		}
		grace := slotGrace
		if s.ID == SlotNight {
			grace = dayEnd - s.At
		}
		st.Fired[s.ID] = now
		if m >= s.At+grace {
			continue // too late to be useful; dropped
		}
		if o, ok := build(st, s.ID, book, why); ok {
			o.Slot = s.ID
			out = append(out, o)
		}
	}
	return out
}

// whyKey is the rotation counter for Merl's why lines. The motivation goes
// out once a day, so the lines move one step a day and every line comes
// round before any repeats.
const whyKey = "why"

func build(st *State, slot string, book Book, why []string) (Outgoing, bool) {
	switch slot {
	case SlotMotivation:
		text := book.Line(st, Arnold, "motivation", nil)
		if len(why) > 0 {
			text += "\n\nYour why: " + why[st.Rotation[whyKey]%len(why)]
			st.Rotation[whyKey]++
		}
		return Outgoing{Voice: Arnold, Channel: ChannelCasa, Text: text}, true

	case SlotMorning:
		if len(st.Chase) == 0 {
			return Outgoing{Voice: Claudia, Channel: ChannelCasa, Text: book.Line(st, Claudia, "morning-empty", nil)}, true
		}
		// One person, not the list: the first one still open. Each tap on
		// Sent or Skip brings the next.
		text := book.Line(st, Claudia, "morning", nil)
		if i, ok := st.firstOpen(); ok {
			text += "\n" + position(st, i) + ": " + personLine(st.Chase[i])
		} else {
			text += fmt.Sprintf("\nAll %d on today's list are already answered.", len(st.Chase))
		}
		return Outgoing{Voice: Claudia, Channel: ChannelCasa, Text: text, Rows: ChaseRows(st)}, true

	case SlotChase1, SlotChase3:
		open := st.openChase()
		if len(open) == 0 {
			return Outgoing{}, false
		}
		names := make([]string, len(open))
		for i, idx := range open {
			names[i] = st.Chase[idx].Name
		}
		vars := map[string]string{"open": strconv.Itoa(len(open)), "names": joinNames(names)}
		text := book.Line(st, Claudia, slot, vars) + "\nNext: " + personLine(st.Chase[open[0]])
		return Outgoing{Voice: Claudia, Channel: ChannelCasa, Text: text, Rows: ChaseRows(st)}, true

	case SlotWorkoutAsk, SlotWorkoutCheck:
		if st.Workout != "" {
			return Outgoing{}, false
		}
		text := book.Line(st, Arnold, slot, nil)
		if slot == SlotWorkoutAsk {
			text += "\n" + workoutLines(st)
		}
		return Outgoing{Voice: Arnold, Channel: ChannelCasa, Text: text, Rows: WorkoutRows(st)}, true

	case SlotMoneyAsk:
		if st.Money != "" {
			return Outgoing{}, false
		}
		text := book.Line(st, Newton, "money-ask", nil)
		if a := strings.TrimSpace(st.MoneyAction); a != "" {
			text += "\nToday's money action: " + clip(a, 300)
		}
		return Outgoing{Voice: Newton, Channel: ChannelCasa, Text: text, Rows: MoneyRows(st), Pending: PendingMoney}, true

	case SlotNight:
		text := book.Line(st, Claudia, "night", nil) + "\n" + ScoreText(st) + "\n" + book.Line(st, Claudia, "night-ask", nil)
		return Outgoing{Voice: Claudia, Channel: ChannelCasa, Text: text, Pending: PendingNight}, true
	}
	return Outgoing{}, false
}

// ChaseRows is one row, for the first open person only: Sent, Skip, and the
// Gmail link when there is one. Merl sees one person at a time, never the
// list. It is nil when nobody is open.
func ChaseRows(st *State) [][]Button {
	i, ok := st.firstOpen()
	if !ok {
		return nil
	}
	first := firstName(st.Chase[i].Name)
	idx := strconv.Itoa(i)
	row := []Button{
		{ID: "chase:sent:" + idx + ":" + st.Day, Label: clip("Sent: "+first, 80), Style: "success"},
		{ID: "chase:skip:" + idx + ":" + st.Day, Label: clip("Skip "+first, 80), Style: "secondary"},
	}
	if link := st.Chase[i].Link; link != "" {
		row = append(row, Button{Label: "Open in Gmail", URL: link})
	}
	return [][]Button{row}
}

// personLine is one person as a message shows them: "**Full Name**, reason",
// with the reason cut at 300 characters.
func personLine(c ChaseItem) string {
	line := "**" + c.Name + "**"
	if r := reason(c, 300); r != "" {
		line += ", " + r
	}
	return line
}

// position is a person's place on today's list, such as "2 of 5".
func position(st *State, i int) string {
	return fmt.Sprintf("%d of %d", i+1, len(st.Chase))
}

// nextLine names the first open person, for the note under a tapped
// message: "Next, 2 of 5: **Full Name**, reason". Empty when nobody is open.
func nextLine(st *State) string {
	i, ok := st.firstOpen()
	if !ok {
		return ""
	}
	return "Next, " + position(st, i) + ": " + personLine(st.Chase[i])
}

// MoneyRows is Did one, Nothing today, and a link to the task list.
func MoneyRows(st *State) [][]Button {
	return [][]Button{{
		{ID: "money:yes:" + st.Day, Label: "Did one", Style: "success"},
		{ID: "money:no:" + st.Day, Label: "Nothing today", Style: "secondary"},
		{Label: "Open tasks", URL: tasksURL},
	}}
}

// WorkoutRows is Done: full, Not today, and a link to the workout card.
// There is no short-session button: a session that counts is the full one.
func WorkoutRows(st *State) [][]Button {
	return [][]Button{{
		{ID: "workout:full:" + st.Day, Label: "Done: full", Style: "success"},
		{ID: "workout:no:" + st.Day, Label: "Not today", Style: "secondary"},
		{Label: "Open workout card", URL: workoutCardURL},
	}}
}

// Tap is a parsed button id.
type Tap struct {
	Group  string // chase, workout, money, now
	Action string
	Index  int
	// Key is what a "Not now" tap puts off: workout, money, or a task key.
	Key string
	Day string
}

// ParseTap reads a button id. "workout:short:<day>" still parses, because
// a message posted before the 15-minute button was removed can still carry
// it; applyTap answers it without recording anything. "now:skip:<key>:<day>"
// is the Not now button on a "now" card.
func ParseTap(id string) (Tap, bool) {
	p := strings.Split(id, ":")
	switch {
	case len(p) == 4 && p[0] == "chase" && (p[1] == "sent" || p[1] == "skip"):
		i, err := strconv.Atoi(p[2])
		if err != nil || i < 0 {
			return Tap{}, false
		}
		return Tap{Group: "chase", Action: p[1], Index: i, Day: p[3]}, true
	case len(p) == 3 && p[0] == "workout" && (p[1] == "full" || p[1] == "short" || p[1] == "no"):
		return Tap{Group: "workout", Action: p[1], Day: p[2]}, true
	case len(p) == 3 && p[0] == "money" && (p[1] == "yes" || p[1] == "no"):
		return Tap{Group: "money", Action: p[1], Day: p[2]}, true
	case len(p) == 4 && p[0] == "now" && p[1] == "skip" && nowKeyRE.MatchString(p[2]):
		return Tap{Group: "now", Action: p[1], Key: p[2], Day: p[3]}, true
	}
	return Tap{}, false
}

// ScoreText is the count for the day so far, in the order Merl reads it:
// people, workout, money.
func ScoreText(st *State) string {
	d := st.today()
	var b strings.Builder
	if d.Total == 0 {
		b.WriteString("People: no list today.")
	} else {
		fmt.Fprintf(&b, "People: %d of %d sent", d.Sent, d.Total)
		if d.Skipped > 0 {
			fmt.Fprintf(&b, ", %d skipped", d.Skipped)
		}
		if open := st.openChase(); len(open) > 0 {
			names := make([]string, len(open))
			for i, idx := range open {
				names[i] = firstName(st.Chase[idx].Name)
			}
			fmt.Fprintf(&b, ", %d open (%s)", len(open), strings.Join(names, ", "))
		}
		b.WriteString(".")
	}
	week := WeekWorkouts(st)
	switch d.Workout {
	case "full":
		b.WriteString("\nWorkout: full session.")
	case "short":
		// Only state saved before the short button was removed has this.
		b.WriteString("\nWorkout: short session, not counted.")
	case "no":
		b.WriteString("\nWorkout: none today.")
	default:
		b.WriteString("\nWorkout: no answer.")
	}
	fmt.Fprintf(&b, " Week: %d of %d.", week, weekTarget(d.Hard))
	switch d.Money {
	case "yes":
		b.WriteString("\nMoney: one action.")
	case "no":
		b.WriteString("\nMoney: zero.")
	default:
		b.WriteString("\nMoney: no answer.")
	}
	if s := Streak(st); s > 1 {
		fmt.Fprintf(&b, "\nStreak: %d days.", s)
	}
	return b.String()
}

// trained counts full sessions only. An old "short" day in the history
// still loads, but it does not count toward the week.
func trained(d DayScore) bool { return d.Workout == "full" }

// goodDay is the streak rule: at least three people reached, or the whole
// list when it is shorter. In a hard week one person is enough.
func goodDay(d DayScore) bool {
	if d.Total == 0 {
		return false
	}
	need := min(3, d.Total)
	if d.Hard {
		need = 1
	}
	return d.Sent >= need
}

// Streak counts good days in a row, ending today when today is already good
// and otherwise ending yesterday, so the number does not drop at breakfast.
func Streak(st *State) int {
	n := 0
	if goodDay(st.today()) {
		n = 1
	}
	prev := st.Day
	for i := len(st.History) - 1; i >= 0; i-- {
		d := st.History[i]
		if !goodDay(d) || !isDayBefore(d.Day, prev) {
			break
		}
		n++
		prev = d.Day
	}
	return n
}

func isDayBefore(day, next string) bool {
	t, err := time.ParseInLocation(dayLayout, next, Phoenix)
	if err != nil {
		return false
	}
	return t.AddDate(0, 0, -1).Format(dayLayout) == day
}

// weekStart is the Monday of the week a Phoenix date falls in.
func weekStart(day string) string {
	t, err := time.ParseInLocation(dayLayout, day, Phoenix)
	if err != nil {
		return day
	}
	back := (int(t.Weekday()) + 6) % 7
	return t.AddDate(0, 0, -back).Format(dayLayout)
}

// WeekWorkouts counts sessions from Monday through today.
func WeekWorkouts(st *State) int {
	start := weekStart(st.Day)
	n := 0
	for _, d := range st.History {
		if d.Day >= start && d.Day < st.Day && trained(d) {
			n++
		}
	}
	if trained(st.today()) {
		n++
	}
	return n
}

// WeekPage is the Friday one-page summary: the week's totals in plain text.
func WeekPage(st *State) string {
	start := weekStart(st.Day)
	days := []DayScore{}
	for _, d := range st.History {
		if d.Day >= start && d.Day < st.Day {
			days = append(days, d)
		}
	}
	days = append(days, st.today())
	var total, sent, skipped, sessions, money, lines int
	for _, d := range days {
		total += d.Total
		sent += d.Sent
		skipped += d.Skipped
		if trained(d) {
			sessions++
		}
		if d.Money == "yes" {
			money++
		}
		if d.Lines {
			lines++
		}
	}
	return fmt.Sprintf("Week of %s, %d days counted.\nPeople: %d of %d sent, %d skipped.\nWorkouts: %d of %d.\nMoney actions: %d.\nThree-line check-ins: %d.",
		start, len(days), sent, total, skipped, sessions, weekTarget(st.hard()), money, lines)
}

// ScoreLine is the one line a finished day adds to pulse/score.md.
func ScoreLine(d DayScore) string {
	orEmpty := func(s string) string {
		if s == "" {
			return "no answer"
		}
		return s
	}
	mode := "normal"
	if d.Hard {
		mode = "hard week"
	}
	lines := "no"
	if d.Lines {
		lines = "yes"
	}
	return fmt.Sprintf("- %s | people %d/%d sent, %d skipped | workout %s | money %s | lines %s | %s",
		d.Day, d.Sent, d.Total, d.Skipped, orEmpty(d.Workout), orEmpty(d.Money), lines, mode)
}

func firstName(name string) string {
	if f := strings.Fields(name); len(f) > 0 {
		return f[0]
	}
	return name
}

func joinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	case 2:
		return names[0] + " and " + names[1]
	}
	return strings.Join(names[:len(names)-1], ", ") + ", and " + names[len(names)-1]
}

// clip shortens s to at most n runes, ending in an ellipsis when cut.
func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}
