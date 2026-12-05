package claudia

import (
	"fmt"
	"hash/fnv"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// Task is one open line of tasks.md. ParseTasks returns them in file order.
type Task struct {
	Title string
	// Priority is "High", "Medium", or "Low".
	Priority string
	// Due is YYYY-MM-DD, empty when the line says "none".
	Due string
}

// The kinds of card the ladder can return, in the order it tries them.
const (
	NowDeadline = "deadline"
	NowWorkout  = "workout"
	NowPerson   = "person"
	NowMoney    = "money"
	NowOverdue  = "overdue"
	NowFree     = "free"
)

// NowCard is the one thing to do right now.
type NowCard struct {
	Kind string
	Text string
	Rows [][]Button
}

const (
	casaTodayURL = "https://merlmartin.com/capture/#today"

	nowFreeText = "Nothing is owed right now. You are free."
	notNowNote  = "Not now. Moved to tomorrow."

	// The "Not now" keys for the two cards that are not tasks. A task's key
	// is taskKey.
	nowKeyWorkout = "workout"
	nowKeyMoney   = "money"

	// nowWorkoutCap is the ideal week. Past it, the ladder stops offering
	// a session.
	nowWorkoutCap = 4
	// Tasks due within deadlineDays count as a deadline; tasks up to
	// overdueDays late are still offered.
	deadlineDays = 2
	overdueDays  = 14
)

var (
	// "- [ ] High | Due: 2026-12-07 | **Bold title.** more text | Added: ..."
	taskLineRE = regexp.MustCompile(`^- \[ \]\s+(?i:(high|medium|low))\s*\|\s*Due:\s*([^|]*?)\s*\|\s*(.*)$`)
	boldRE     = regexp.MustCompile(`\*\*(.+?)\*\*`)
	addedRE    = regexp.MustCompile(`\s*\|\s*Added:`)
	nowKeyRE   = regexp.MustCompile(`^(?:workout|money|t[0-9a-f]{8})$`)

	// taskSections are the "## " headings whose lines count. Parked, Pending
	// Review, Archive, Dropped, and anything else are not owed today.
	taskSections = map[string]bool{"business": true, "personal": true, "financial": true}
	priorityRank = map[string]int{"High": 0, "Medium": 1, "Low": 2}
	priorityName = map[string]string{"high": "High", "medium": "Medium", "low": "Low"}
)

// ParseTasks reads the open tasks out of tasks.md: the "- [ ]" lines under
// "## Business", "## Personal", and "## Financial". Done lines and lines in
// any other section are skipped.
func ParseTasks(md string) []Task {
	var out []Task
	counted := false
	for _, line := range strings.Split(md, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "## ") {
			counted = taskSections[strings.ToLower(strings.TrimSpace(t[3:]))]
			continue
		}
		if !counted {
			continue
		}
		m := taskLineRE.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		title := taskTitle(m[3])
		if title == "" {
			continue
		}
		due := m[2]
		if _, err := time.Parse(dayLayout, due); err != nil {
			due = ""
		}
		out = append(out, Task{Title: title, Priority: priorityName[strings.ToLower(m[1])], Due: due})
	}
	return out
}

// taskTitle is the first bold span of a task line, or the text before
// " | Added:" when nothing is bold. It is one line, without "**", at most
// 200 characters.
func taskTitle(body string) string {
	title := ""
	if m := boldRE.FindStringSubmatch(body); m != nil {
		title = m[1]
	}
	if strings.Trim(title, "* ") == "" {
		title = addedRE.Split(body, 2)[0]
	}
	title = strings.ReplaceAll(title, "**", "")
	return clip(strings.Join(strings.Fields(title), " "), 200)
}

// taskKey names a task in a "Not now" button: "t" and eight hex digits of
// the FNV-1a hash of its title. It is short, so the button id stays far
// under Discord's 100-character limit, and it is the same every time the
// file is read.
func taskKey(t Task) string {
	h := fnv.New32a()
	h.Write([]byte(t.Title))
	return fmt.Sprintf("t%08x", h.Sum32())
}

// Now picks the one thing to do, by a fixed ladder; the first rung that
// matches wins:
//
//  1. a task due today or in the next two days
//  2. the workout, once the clock is at or past the workout ask
//  3. the first open person on today's list
//  4. the workout, before the workout ask
//  5. today's money action
//  6. a task up to 14 days late
//  7. nothing: free
//
// A "Not now" tap puts an item's key in st.NowSkipped, which takes it off
// the ladder until the day rolls. Now is a pure function of the state, the
// clock, and the tasks.
func Now(st *State, now time.Time, tasks []Task) NowCard {
	local := now.In(Phoenix)
	day := func(offset int) string { return local.AddDate(0, 0, offset).Format(dayLayout) }
	skipped := func(key string) bool { return slices.Contains(st.NowSkipped, key) }

	if t, ok := pickTask(tasks, day(0), day(deadlineDays), skipped, func(a, b Task) bool {
		if a.Due != b.Due {
			return a.Due < b.Due
		}
		return priorityRank[a.Priority] < priorityRank[b.Priority]
	}); ok {
		return taskCard(st, NowDeadline, t, "Due "+formatDue(t.Due, "Monday, Jan 2")+".")
	}

	workout := st.Workout == "" && WeekWorkouts(st) < nowWorkoutCap && !skipped(nowKeyWorkout)
	if workout && pastWorkoutAsk(st, now) {
		return workoutCard(st)
	}

	if i, ok := st.firstOpen(); ok {
		return NowCard{
			Kind: NowPerson,
			Text: "Now, " + position(st, i) + ": " + personLine(st.Chase[i]),
			Rows: ChaseRows(st),
		}
	}

	if workout {
		return workoutCard(st)
	}

	if action := strings.TrimSpace(st.MoneyAction); st.Money == "" && action != "" && !skipped(nowKeyMoney) {
		row := append(MoneyRows(st)[0], notNowButton(st, nowKeyMoney))
		return NowCard{Kind: NowMoney, Text: "Now: money. " + clip(action, 300), Rows: [][]Button{row}}
	}

	if t, ok := pickTask(tasks, day(-overdueDays), day(-1), skipped, func(a, b Task) bool {
		if a.Priority != b.Priority {
			return priorityRank[a.Priority] < priorityRank[b.Priority]
		}
		return a.Due > b.Due
	}); ok {
		return taskCard(st, NowOverdue, t, "Was due "+formatDue(t.Due, "Jan 2")+".")
	}

	return NowCard{Kind: NowFree, Text: nowFreeText}
}

// Voice is who says the card: Arnold for the workout, Newton for money,
// Claudia for everything else.
func (c NowCard) Voice() Voice {
	switch c.Kind {
	case NowWorkout:
		return Arnold
	case NowMoney:
		return Newton
	}
	return Claudia
}

// Outgoing is the card as a message to #casa. A reply to the money card
// means the same as a reply to the money ask.
func (c NowCard) Outgoing() Outgoing {
	o := Outgoing{Voice: c.Voice(), Channel: ChannelCasa, Text: c.Text, Rows: c.Rows}
	if c.Kind == NowMoney {
		o.Pending = PendingMoney
	}
	return o
}

// pickTask returns the first task, by less and then by file order, that is
// due from one day through another and was not put off today.
func pickTask(tasks []Task, from, to string, skipped func(string) bool, less func(a, b Task) bool) (Task, bool) {
	var hits []Task
	for _, t := range tasks {
		if t.Due != "" && t.Due >= from && t.Due <= to && !skipped(taskKey(t)) {
			hits = append(hits, t)
		}
	}
	if len(hits) == 0 {
		return Task{}, false
	}
	sort.SliceStable(hits, func(i, j int) bool { return less(hits[i], hits[j]) })
	return hits[0], true
}

func taskCard(st *State, kind string, t Task, when string) NowCard {
	return NowCard{
		Kind: kind,
		Text: "Now: " + sentence(t.Title) + " " + when,
		Rows: [][]Button{{
			{Label: "Open in Casa", URL: casaTodayURL},
			notNowButton(st, taskKey(t)),
		}},
	}
}

func workoutCard(st *State) NowCard {
	row := append(WorkoutRows(st)[0], notNowButton(st, nowKeyWorkout))
	return NowCard{Kind: NowWorkout, Text: "Now: train. " + workoutLines(st), Rows: [][]Button{row}}
}

func notNowButton(st *State, key string) Button {
	return Button{ID: "now:skip:" + key + ":" + st.Day, Label: "Not now", Style: "secondary"}
}

// pastWorkoutAsk reports whether the clock is at or past today's workout
// ask. In a job day with no room for the ask, it never is.
func pastWorkoutAsk(st *State, now time.Time) bool {
	for _, s := range Slots(st.Mode) {
		if s.ID == SlotWorkoutAsk {
			return minutesOf(now) >= s.At
		}
	}
	return false
}

// formatDue renders a YYYY-MM-DD date for a card, such as "Monday, Dec 7".
func formatDue(due, layout string) string {
	t, err := time.Parse(dayLayout, due)
	if err != nil {
		return due
	}
	return t.Format(layout)
}

// sentence ends a title with exactly one full stop, so "Pay the bill." and
// "Pay the bill" read the same on a card. A title that already ends a
// sentence another way, or was cut short, is left as it is.
func sentence(title string) string {
	title = strings.TrimRight(title, " .")
	if strings.HasSuffix(title, "…") || strings.HasSuffix(title, "!") || strings.HasSuffix(title, "?") {
		return title
	}
	return title + "."
}
