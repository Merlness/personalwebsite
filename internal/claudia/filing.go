package claudia

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Files is the storage seam over the life-organizer repo. lifeorg.Client is
// the real implementation.
type Files interface {
	Get(ctx context.Context, path string) (string, error)
	Put(ctx context.Context, path, content, message string) error
	List(ctx context.Context, dir string) ([]string, error)
}

const (
	pathInbox          = "inbox.md"
	pathTasks          = "tasks.md"
	pathBrief          = "pulse/daily-brief.md"
	pathThreads        = "pulse/threads.md"
	pathWorkoutCapture = "pulse/workout-capture.md"
	pathWorkoutLedger  = "pulse/workout-ledger.md"
	pathTodayWorkout   = "pulse/today-workout.md"
	pathFoodLog        = "pulse/food-log.md"
	pathMoneyLog       = "pulse/money-log.md"
	pathDailyLines     = "pulse/daily-lines.md"
	pathScore          = "pulse/score.md"
	// pathContacted is the shared "already handled" list. Any session (a
	// Claude Code chat, a routine, Merl by hand) appends one line when Merl
	// reached someone, and the bot stops chasing that person today.
	pathContacted = "pulse/contacted.md"
	dirPeople     = "people"
	dirSouls      = "assistant/souls"
	// pathWhy holds Merl's own "why" lines. One goes under the 7:15
	// motivation each day. He owns the file; the bot only reads it.
	pathWhy = "assistant/why.md"

	source = "discord"
	// maxRaw bounds one stored message. Discord caps a message at 2,000
	// characters; a screenshot's text can add more.
	maxRaw = 6000
)

// ContactLine is one line for pulse/contacted.md, kept with its day and
// name so a retry can still apply the once-per-person-per-day rule.
type ContactLine struct {
	Day  string `json:"day"`
	Name string `json:"name"`
	Line string `json:"line"`
}

// NewContactLine is "- YYYY-MM-DD HH:MM | Full Name | how", in Phoenix time.
func NewContactLine(name, how string, now time.Time) ContactLine {
	return ContactLine{
		Day:  dayOf(now),
		Name: name,
		Line: "- " + now.In(Phoenix).Format("2006-01-02 15:04") + " | " + oneLine(name) + " | " + oneLine(how),
	}
}

func notFound(err error) bool {
	return err != nil && strings.Contains(err.Error(), "not found")
}

// update reads a file, applies edit, and writes it back. A missing file is
// passed to edit as an empty string. One retry covers a write that raced
// another commit to the same file.
func update(ctx context.Context, f Files, path, message string, edit func(old string) string) error {
	_, err := updateIf(ctx, f, path, message, func(old string) (string, bool) { return edit(old), true })
	return err
}

// updateIf is update with a way out: when edit returns false, nothing is
// written and wrote is false.
func updateIf(ctx context.Context, f Files, path, message string, edit func(old string) (string, bool)) (wrote bool, err error) {
	var last error
	for range 2 {
		old, err := f.Get(ctx, path)
		if err != nil && !notFound(err) {
			return false, err
		}
		next, ok := edit(old)
		if !ok {
			return false, nil
		}
		if last = f.Put(ctx, path, next, message); last == nil {
			return true, nil
		}
	}
	return false, last
}

// oneLine flattens a message to a single line and bounds its length, so it
// fits the one-entry-per-line files it lands in.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return clip(s, maxRaw)
}

var nonSlug = regexp.MustCompile(`[^a-z0-9\s]`)

// BuildEntry is the inbox.md / workout-capture.md entry, in the same format
// the capture PWA writes (static/capture/js/capture-entry.js), so the morning
// run and the phone app parse both sources alike.
func BuildEntry(text string, now time.Time) string {
	l := now.In(Phoenix)
	words := strings.Fields(nonSlug.ReplaceAllString(strings.ToLower(text), ""))
	if len(words) > 3 {
		words = words[:3]
	}
	slug := strings.Join(words, "-")
	if slug == "" {
		slug = "note"
	}
	return fmt.Sprintf("- [ ] id: %s-%s | Captured: %s | Source: %s | Raw: %s",
		l.Format("20060102-150405"), slug, l.Format("2006-01-02 15:04"), source, oneLine(text))
}

var blankRuns = regexp.MustCompile(`\n{3,}`)

// InsertUnderUnprocessed puts an entry at the top of the "## Unprocessed"
// section, creating the section when the file has none.
func InsertUnderUnprocessed(content, entry string) string {
	lines := strings.Split(content, "\n")
	for i, l := range lines {
		if strings.EqualFold(strings.TrimSpace(l), "## unprocessed") {
			out := append([]string{}, lines[:i+1]...)
			out = append(out, "", entry)
			out = append(out, lines[i+1:]...)
			return blankRuns.ReplaceAllString(strings.Join(out, "\n"), "\n\n")
		}
	}
	joined := strings.TrimRight(content, "\n") + "\n\n## Unprocessed\n\n" + entry + "\n"
	return blankRuns.ReplaceAllString(strings.TrimLeft(joined, "\n"), "\n\n")
}

// Slug turns a name into a file name: "Tammy Abernethy" -> "tammy-abernethy".
// Accents are folded for the common Spanish letters so "Doña" files as "dona".
func Slug(name string) string {
	fold := strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u", "ñ", "n")
	var b strings.Builder
	dash := false
	for _, r := range fold.Replace(strings.ToLower(strings.TrimSpace(name))) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case unicode.IsSpace(r) || r == '-' || r == '_':
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.TrimRight(b.String(), "-")
}

func titleName(name string) string {
	words := strings.Fields(name)
	for i, w := range words {
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

// Resolved is where a person's note goes.
type Resolved struct {
	Slug      string
	Name      string
	Ambiguous bool
}

// ResolvePerson matches a name from a message to a person file. A full name
// maps straight to its slug. A lone first name matches when exactly one known
// person has it, counting both existing files and today's list; with more
// than one match the note is not filed to a guess.
func ResolvePerson(name string, existing []string, today []ChaseItem) Resolved {
	slug := Slug(name)
	if slug == "" {
		return Resolved{Ambiguous: true}
	}
	known := map[string]string{} // slug -> display name
	for _, p := range existing {
		base := strings.TrimSuffix(strings.TrimPrefix(p, dirPeople+"/"), ".md")
		if base != "" && !strings.HasPrefix(base, "_") && !strings.Contains(base, "/") {
			known[base] = ""
		}
	}
	for _, c := range today {
		if s := Slug(c.Name); s != "" {
			known[s] = c.Name
		}
	}
	display := func(s string) string {
		if n := known[s]; n != "" {
			return n
		}
		return titleName(strings.ReplaceAll(s, "-", " "))
	}
	if _, ok := known[slug]; ok {
		return Resolved{Slug: slug, Name: display(slug)}
	}
	if !strings.Contains(slug, "-") {
		var hits []string
		for s := range known {
			if s == slug || strings.HasPrefix(s, slug+"-") {
				hits = append(hits, s)
			}
		}
		switch len(hits) {
		case 1:
			return Resolved{Slug: hits[0], Name: display(hits[0])}
		case 0:
		default:
			return Resolved{Name: titleName(name), Ambiguous: true}
		}
	}
	return Resolved{Slug: slug, Name: titleName(name)}
}

// NewPersonFile is the template from Life Organizer/docs/crm-plan.md.
func NewPersonFile(name, day string) string {
	return fmt.Sprintf(`---
tags: [person]
aliases: []
created: %s
name: %s
email: []
phone:
org:
role:
met:
source: discord
status: active
opt_out: false
next:
next_by:
---

# %s

## Context

## Notes

## Log
`, day, name, name)
}

// AppendLog adds one line to the end of the "## Log" section of a person
// file, creating the section when it is missing.
func AppendLog(content, line string) string {
	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	start := -1
	for i, l := range lines {
		if strings.EqualFold(strings.TrimSpace(l), "## log") {
			start = i
			break
		}
	}
	if start == -1 {
		return strings.Join(lines, "\n") + "\n\n## Log\n" + line + "\n"
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}
	// Insert after the last non-blank line of the section.
	at := end
	for at > start+1 && strings.TrimSpace(lines[at-1]) == "" {
		at--
	}
	out := append([]string{}, lines[:at]...)
	out = append(out, line)
	if end < len(lines) {
		out = append(out, "")
	}
	out = append(out, lines[end:]...)
	return strings.Join(out, "\n") + "\n"
}

// appendDated adds "- <stamp> | text" to a simple log file, creating the file
// with Obsidian frontmatter the first time.
func appendDated(old, title, tag, text string, now time.Time) string {
	if strings.TrimSpace(old) == "" {
		old = fmt.Sprintf("---\ntags: [%s, pulse]\ncreated: %s\n---\n\n# %s\n\nNewest at the bottom. Written by the Discord assistant.\n",
			tag, dayOf(now), title)
	}
	return strings.TrimRight(old, "\n") + "\n- " + now.In(Phoenix).Format("2006-01-02 15:04") + " | " + oneLine(text) + "\n"
}

func fileInbox(ctx context.Context, f Files, text string, now time.Time) error {
	entry := BuildEntry(text, now)
	return update(ctx, f, pathInbox, "claudia: capture", func(old string) string {
		return InsertUnderUnprocessed(old, entry)
	})
}

func fileWorkout(ctx context.Context, f Files, text string, now time.Time) error {
	entry := BuildEntry(text, now)
	return update(ctx, f, pathWorkoutCapture, "claudia: workout capture", func(old string) string {
		if strings.TrimSpace(old) == "" {
			old = "# Workout Capture\n"
		}
		return InsertUnderUnprocessed(old, entry)
	})
}

func fileLog(ctx context.Context, f Files, path, title, tag, text string, now time.Time) error {
	return update(ctx, f, path, "claudia: "+tag, func(old string) string {
		return appendDated(old, title, tag, text, now)
	})
}

func filePerson(ctx context.Context, f Files, r Resolved, text string, now time.Time) (created bool, err error) {
	path := dirPeople + "/" + r.Slug + ".md"
	line := "- " + dayOf(now) + " (Discord) " + oneLine(text)
	err = update(ctx, f, path, "claudia: note for "+r.Slug, func(old string) string {
		created = strings.TrimSpace(old) == ""
		if created {
			old = NewPersonFile(r.Name, dayOf(now))
		}
		return AppendLog(old, line)
	})
	return created, err
}

func fileScore(ctx context.Context, f Files, d DayScore, now time.Time) error {
	return update(ctx, f, pathScore, "claudia: score "+d.Day, func(old string) string {
		if strings.TrimSpace(old) == "" {
			old = fmt.Sprintf("---\ntags: [score, pulse]\ncreated: %s\n---\n\n# Score\n\nOne line per day, newest at the bottom. Written by the Discord assistant.\n", dayOf(now))
		}
		return strings.TrimRight(old, "\n") + "\n" + ScoreLine(d) + "\n"
	})
}

// fileContacted appends one line to pulse/contacted.md, at the end of the
// file (the "## Log" section is last). It writes nothing when that person
// already has a line for the same day: one receipt per person per day, so a
// repeat tap, a retry, or a restart never adds a second line.
func fileContacted(ctx context.Context, f Files, c ContactLine) error {
	_, err := updateIf(ctx, f, pathContacted, "claudia: contacted "+Slug(c.Name), func(old string) (string, bool) {
		slug := Slug(c.Name)
		for _, prev := range ParseContacted(old, c.Day) {
			if Slug(prev.Name) == slug {
				return "", false
			}
		}
		if strings.TrimSpace(old) == "" {
			old = fmt.Sprintf("---\ntags: [contacted, pulse, assistant]\ncreated: %s\n---\n\n# Contacted\n\n## Log\n\n", c.Day)
		}
		if !strings.HasSuffix(old, "\n") {
			old += "\n"
		}
		return old + c.Line + "\n", true
	})
	return err
}

// Contact is one line of pulse/contacted.md. Skipped is true when the note
// starts with "skipped": Merl decided not to reach that person today.
type Contact struct {
	Name    string
	Note    string
	Skipped bool
}

// ParseContacted returns the people reached on one Phoenix day. A line is
// "- YYYY-MM-DD[ HH:MM] | Name | note"; the note is optional, and lines for
// other days, headings, and prose are ignored.
func ParseContacted(md, day string) []Contact {
	var out []Contact
	for _, line := range strings.Split(md, "\n") {
		t, ok := strings.CutPrefix(strings.TrimSpace(line), "- ")
		if !ok {
			continue
		}
		parts := strings.Split(t, "|")
		if len(parts) < 2 {
			continue
		}
		stamp := strings.TrimSpace(parts[0])
		if !strings.HasPrefix(stamp, day) {
			continue
		}
		name := strings.TrimSpace(parts[1])
		if name == "" {
			continue
		}
		c := Contact{Name: name}
		if len(parts) > 2 {
			c.Note = strings.TrimSpace(strings.Join(parts[2:], "|"))
			c.Skipped = strings.HasPrefix(strings.ToLower(c.Note), "skipped")
		}
		out = append(out, c)
	}
	return out
}

// MatchChase finds the open list entry a name refers to: the same full name,
// or a lone first name that only one open entry has. -1 means no safe match.
func MatchChase(chase []ChaseItem, name string) int {
	slug := Slug(name)
	if slug == "" {
		return -1
	}
	hit := -1
	for i, c := range chase {
		if c.Status != ChaseOpen {
			continue
		}
		cs := Slug(c.Name)
		if cs == slug {
			return i
		}
		if !strings.Contains(slug, "-") && (cs == slug || strings.HasPrefix(cs, slug+"-")) {
			if hit != -1 {
				return -1 // two open people share that first name
			}
			hit = i
		}
	}
	return hit
}
