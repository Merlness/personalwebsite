// Package claudia is the core of Merl's Discord assistant: three voices
// (Doña Claudia, Arnold, Newton) that share one memory and one daily message
// budget. Everything here is transport-free. The Discord adapter lives in
// internal/discordbot and talks to this package through Service.
package claudia

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Voice string

const (
	Claudia Voice = "claudia"
	Arnold  Voice = "arnold"
	Newton  Voice = "newton"
)

// Phoenix has no DST, so a fixed offset is exact year-round.
var Phoenix = time.FixedZone("America/Phoenix", -7*3600)

const dayLayout = "2006-01-02"

const (
	ModeFounder = "founder"
	ModeJob     = "job"
)

// Mode is how the day is shaped. Hard week is an overlay on either kind, so a
// hard week during a job keeps the job hours.
type Mode struct {
	Kind string `json:"kind"`
	// JobStart and JobEnd are minutes after midnight, used when Kind is job.
	JobStart int `json:"job_start,omitempty"`
	JobEnd   int `json:"job_end,omitempty"`
	// HardUntil is the last Phoenix date of a hard week, empty when off.
	HardUntil string `json:"hard_until,omitempty"`
}

const (
	ChaseOpen    = "open"
	ChaseSent    = "sent"
	ChaseSkipped = "skipped"
)

type ChaseItem struct {
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
	// Org, Ask, and Link come from pulse/threads.md: who the person is, what
	// Merl owes them, and a link to the Gmail thread with the ready draft.
	Org    string `json:"org,omitempty"`
	Ask    string `json:"ask,omitempty"`
	Link   string `json:"link,omitempty"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// Pending records what a reply to one of the bot's messages means, so the
// answer to "three lines" or "send me the numbers" skips the sorter.
type Pending struct {
	Kind string `json:"kind"`
	Day  string `json:"day"`
}

const (
	PendingNight   = "night"
	PendingMoney   = "money"
	PendingWorkout = "workout"
)

// DayScore is one finished day. It is what the weekly page is built from.
type DayScore struct {
	Day     string `json:"day"`
	Total   int    `json:"total"`
	Sent    int    `json:"sent"`
	Skipped int    `json:"skipped"`
	Workout string `json:"workout,omitempty"` // "", full, no; "short" only in old history
	Money   string `json:"money,omitempty"`   // "", yes, no
	Lines   bool   `json:"lines,omitempty"`
	Hard    bool   `json:"hard,omitempty"`
}

type State struct {
	// Day is the Phoenix date the daily fields below belong to.
	Day  string `json:"day"`
	Mode Mode   `json:"mode"`

	QuietUntil time.Time `json:"quiet_until,omitempty"`

	Chase       []ChaseItem `json:"chase,omitempty"`
	ChaseLoaded bool        `json:"chase_loaded,omitempty"`
	BriefTried  time.Time   `json:"brief_tried,omitempty"`
	// Enriched is true once today's list got its reasons from the ledger.
	Enriched bool `json:"enriched,omitempty"`
	// ContactedRead is when pulse/contacted.md was last read.
	ContactedRead time.Time `json:"contacted_read,omitempty"`
	AllDoneSaid   bool      `json:"all_done_said,omitempty"`

	Workout string `json:"workout,omitempty"`
	Money   string `json:"money,omitempty"`
	Lines   bool   `json:"lines,omitempty"`

	// WorkoutPlan and MoneyAction are today's "## Workout" and "## Money"
	// lines from the morning brief. Empty when the brief has neither.
	WorkoutPlan string `json:"workout_plan,omitempty"`
	MoneyAction string `json:"money_action,omitempty"`

	// NowSkipped holds the keys Merl put off with "Not now" on a "now" card:
	// workout, money, or a task key. The ladder leaves them out until the
	// day rolls. A state file from before this field loads with none.
	NowSkipped []string `json:"now_skipped,omitempty"`

	// Fired maps a slot id to when it was sent (or dropped) today.
	Fired map[string]time.Time `json:"fired,omitempty"`
	// Rotation counts uses of each voice/kind so lines rotate instead of repeat.
	Rotation map[string]int `json:"rotation,omitempty"`
	// Pending maps a bot message id to what a reply to it means.
	Pending map[string]Pending `json:"pending,omitempty"`
	// Calls is the number of model calls made today, for the spend cap.
	Calls int `json:"calls,omitempty"`
	// Unsaved holds captures whose file write failed. Tick files them to the
	// inbox once GitHub answers again, so an outage never loses Merl's words.
	Unsaved []string `json:"unsaved,omitempty"`
	// UnsavedContacts holds pulse/contacted.md lines whose write failed. Tick
	// writes them once GitHub answers again; the tap itself already counted.
	UnsavedContacts []ContactLine `json:"unsaved_contacts,omitempty"`

	History []DayScore `json:"history,omitempty"`
}

func (s *State) hard() bool {
	return s.Mode.HardUntil != "" && s.Day != "" && s.Day <= s.Mode.HardUntil
}

func (s *State) openChase() []int {
	var out []int
	for i, c := range s.Chase {
		if c.Status == ChaseOpen {
			out = append(out, i)
		}
	}
	return out
}

// firstOpen is the index of the first person still open on today's list.
func (s *State) firstOpen() (int, bool) {
	for i, c := range s.Chase {
		if c.Status == ChaseOpen {
			return i, true
		}
	}
	return 0, false
}

func (s *State) today() DayScore {
	d := DayScore{Day: s.Day, Total: len(s.Chase), Workout: s.Workout, Money: s.Money, Lines: s.Lines, Hard: s.hard()}
	for _, c := range s.Chase {
		switch c.Status {
		case ChaseSent:
			d.Sent++
		case ChaseSkipped:
			d.Skipped++
		}
	}
	return d
}

// StateStore persists the one State. StateFile is the real one; the
// memory store backs tests and a boot with no writable volume.
type StateStore interface {
	Load() (*State, error)
	Save(*State) error
}

type MemoryStore struct {
	mu sync.Mutex
	st *State
}

func (m *MemoryStore) Load() (*State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st == nil {
		return newState(), nil
	}
	return clone(m.st)
}

func (m *MemoryStore) Save(s *State) error {
	c, err := clone(s)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st = c
	return nil
}

func clone(s *State) (*State, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	out := newState()
	if err := json.Unmarshal(b, out); err != nil {
		return nil, err
	}
	out.ensureMaps()
	return out, nil
}

func newState() *State {
	s := &State{Mode: Mode{Kind: ModeFounder}}
	s.ensureMaps()
	return s
}

func (s *State) ensureMaps() {
	if s.Fired == nil {
		s.Fired = map[string]time.Time{}
	}
	if s.Rotation == nil {
		s.Rotation = map[string]int{}
	}
	if s.Pending == nil {
		s.Pending = map[string]Pending{}
	}
	if s.Mode.Kind == "" {
		s.Mode.Kind = ModeFounder
	}
}

// StateFile keeps the state as one JSON file, written through a temp file and
// a rename so a crash mid-write never leaves a half-written state behind.
type StateFile struct {
	Path string
}

func (f StateFile) Load() (*State, error) {
	b, err := os.ReadFile(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return newState(), nil
	}
	if err != nil {
		return nil, err
	}
	s := newState()
	if err := json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	s.ensureMaps()
	return s, nil
}

func (f StateFile) Save(s *State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.Path), ".claudia-state-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), f.Path)
}
