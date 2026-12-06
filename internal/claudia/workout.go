package claudia

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"personalwebsite/internal/lifeorg"
)

const (
	// WorkoutTarget is the weekly floor Merl set: full sessions of about 45
	// minutes. Four is the ideal week, so Arnold keeps asking past three.
	WorkoutTarget = 3
	// HardWorkoutTarget replaces it in a hard week. The session stays full.
	HardWorkoutTarget = 2

	workoutCardURL = "https://merlmartin.com/capture/#workout"
	tasksURL       = "https://merlmartin.com/capture/#tasks"
)

// weekTarget is the number of full sessions the week asks for.
func weekTarget(hard bool) int {
	if hard {
		return HardWorkoutTarget
	}
	return WorkoutTarget
}

var (
	// "Day 1, Absolute Force, 45 minutes." in the brief, and "Active workout
	// selected: Day 1, Absolute Force (week of 11/30, ...)" in today-workout.
	workoutDayRE     = regexp.MustCompile(`Day (\d+), ([^,.(\n]+)`)
	workoutMinutesRE = regexp.MustCompile(`(\d+) minutes`)
	activeWorkoutRE  = regexp.MustCompile(`Active workout selected:\s*(.*)`)
)

func workoutDay(s string) (num, name string, ok bool) {
	m := workoutDayRE.FindStringSubmatch(s)
	if m == nil {
		return "", "", false
	}
	name = strings.TrimSpace(m[2])
	return m[1], name, name != ""
}

// PlanSentence turns the brief's Workout line into what Arnold says:
// "Today is Day 1, Absolute Force, 45 minutes." A line in another shape is
// passed on as written, minus the brief's own week count, which the bot
// replaces with its own. Empty when the brief had no Workout line.
func PlanSentence(plan string) string {
	plan = strings.TrimSpace(plan)
	if plan == "" {
		return ""
	}
	if num, name, ok := workoutDay(plan); ok {
		s := "Today is Day " + num + ", " + name
		if m := workoutMinutesRE.FindStringSubmatch(plan); m != nil {
			s += ", " + m[1] + " minutes"
		}
		return s + "."
	}
	if i := strings.Index(strings.ToLower(plan), "week:"); i >= 0 {
		plan = plan[:i]
	}
	plan = strings.TrimRight(strings.TrimSpace(plan), ".")
	if plan == "" {
		return ""
	}
	return "Today: " + clip(plan, 200) + "."
}

// workoutLines is what Arnold adds under his soul line at 11:00: the day's
// plan when the brief has one, and the week's count of full sessions.
func workoutLines(st *State) string {
	week := fmt.Sprintf("Week: %d of %d.", WeekWorkouts(st), weekTarget(st.hard()))
	if p := PlanSentence(st.WorkoutPlan); p != "" {
		return p + " " + week
	}
	return week
}

// LedgerLabel names a ledger entry "Day 1: Absolute Force". It reads the
// brief's Workout line first, then the "Active workout selected:" line of
// pulse/today-workout.md, and falls back to "Workout".
func LedgerLabel(plan, todayWorkout string) string {
	if num, name, ok := workoutDay(plan); ok {
		return "Day " + num + ": " + name
	}
	if m := activeWorkoutRE.FindStringSubmatch(todayWorkout); m != nil {
		if num, name, ok := workoutDay(m[1]); ok {
			return "Day " + num + ": " + name
		}
	}
	return "Workout"
}

// fileLedger appends a dated entry for a full session to
// pulse/workout-ledger.md. When the ledger already has an entry for today
// (the app may have logged it with loads first), it writes nothing.
func fileLedger(ctx context.Context, f Files, label string, now time.Time) error {
	day := dayOf(now)
	_, err := lifeorg.Update(ctx, f, pathWorkoutLedger, "claudia: workout "+day, func(old string) (string, bool) {
		for _, l := range strings.Split(old, "\n") {
			if strings.HasPrefix(strings.TrimSpace(l), "## "+day+" | ") {
				return "", false
			}
		}
		entry := fmt.Sprintf("## %s | %s\n\nSource: Discord tap at %s. Full session. Loads not reported; log them on the app card.\n",
			day, label, now.In(Phoenix).Format("15:04"))
		if strings.TrimSpace(old) == "" {
			return entry, true
		}
		return strings.TrimRight(old, "\n") + "\n\n" + entry, true
	})
	return err
}
