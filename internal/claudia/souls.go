package claudia

import (
	"strings"
)

// Soul is one voice: its display name, its avatar, and the lines it can say.
// The lines live in a markdown file Merl edits; the bot only reads them.
type Soul struct {
	Name   string
	Avatar string
	Lines  map[string][]string
}

type Book map[Voice]Soul

var defaultNames = map[Voice]string{
	Claudia: "Doña Claudia",
	Arnold:  "Arnold",
	Newton:  "Newton",
}

// fallback is the plain line for each kind, used when a soul file is missing
// or has no entry for it. These keep the bot working; the personality lives
// in the soul files.
var fallback = map[string]string{
	"morning":       "Good morning. Here are today's people.",
	"morning-empty": "Good morning. No list arrived from the morning run today.",
	"chase-1":       "{open} still open: {names}.",
	"chase-3":       "Last call today. {open} still open: {names}.",
	"sent":          "{name} is marked sent.",
	"skipped":       "{name} is skipped.",
	"all-done":      "Every name on today's list is answered.",
	"filed":         "Saved to {where}.",
	"follow-up":     "The follow-up is in the inbox too.",
	"night":         "Here is today's count.",
	"night-ask":     "Reply with three lines: done, next, need.",
	"lines-filed":   "Three lines saved.",
	"hard-on":       "Hard week is on for seven days. The workout target drops to two full sessions.",
	"hard-off":      "Hard week is off.",
	"job-on":        "Job mode is on. Quiet from {start} to {end}.",
	"founder-on":    "Founder mode is on.",
	"quiet":         "Quiet until {until}.",
	"wake":          "Messages are back on.",
	"inbox":         "That is in the inbox for the morning run.",
	"budget":        "The model budget for today is used. That is in the inbox as written.",
	"which":         "I know more than one {name}. That is in the inbox for now. Send the full name next time.",
	"error":         "Something failed on my side. Try again in a minute.",
	"parked":        "GitHub did not answer, so I kept your words here. I will file them when it is back.",
	"motivation":    "Up. The day does not care how you feel. Do the first hard thing.",
	"workout-ask":   "Is today a training day? What time?",
	"workout-check": "Did you train today?",
	"workout-done":  "Session recorded. Reply with your numbers.",
	"workout-no":    "No session today. Recorded.",
	"workout-filed": "Workout logged.",
	"food-filed":    "Food logged.",
	"money-ask":     "What moved money today?",
	"money-yes":     "One money action recorded. Reply with the detail.",
	"money-no":      "Zero money actions recorded.",
	"money-filed":   "Logged in the money file.",
}

// ParseSoul reads a soul file. The frontmatter gives name and avatar; every
// "### kind" heading under "## Lines" starts a list of "- " bullet lines.
func ParseSoul(md string) Soul {
	s := Soul{Lines: map[string][]string{}}
	lines := strings.Split(md, "\n")
	i := 0
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i = 1; i < len(lines); i++ {
			l := strings.TrimSpace(lines[i])
			if l == "---" {
				i++
				break
			}
			if v, ok := strings.CutPrefix(l, "name:"); ok {
				s.Name = strings.TrimSpace(v)
			}
			if v, ok := strings.CutPrefix(l, "avatar:"); ok {
				s.Avatar = strings.TrimSpace(v)
			}
		}
	}
	inLines := false
	kind := ""
	for ; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		switch {
		case strings.HasPrefix(l, "## "):
			inLines = strings.EqualFold(strings.TrimSpace(l[3:]), "lines")
			kind = ""
		case inLines && strings.HasPrefix(l, "### "):
			kind = strings.ToLower(strings.TrimSpace(l[4:]))
		case inLines && kind != "" && strings.HasPrefix(l, "- "):
			if text := strings.TrimSpace(l[2:]); text != "" {
				s.Lines[kind] = append(s.Lines[kind], text)
			}
		}
	}
	return s
}

// ParseWhy reads assistant/why.md, Merl's own reasons in his own words: the
// "- " bullets under "## Lines", up to the next "## " heading. HTML comments
// (one line or several) and empty bullets are skipped.
func ParseWhy(md string) []string {
	var out []string
	inLines, inComment := false, false
	for _, raw := range strings.Split(md, "\n") {
		l := strings.TrimSpace(raw)
		if inComment {
			inComment = !strings.Contains(l, "-->")
			continue
		}
		if strings.HasPrefix(l, "<!--") {
			inComment = !strings.Contains(l, "-->")
			continue
		}
		switch {
		case strings.HasPrefix(l, "## "):
			inLines = strings.EqualFold(strings.TrimSpace(l[3:]), "lines")
		case inLines && (l == "-" || strings.HasPrefix(l, "- ")):
			text := strings.TrimSpace(strings.TrimPrefix(l, "-"))
			if text != "" && !strings.HasPrefix(text, "<!--") {
				out = append(out, text)
			}
		}
	}
	return out
}

func (b Book) soul(v Voice) Soul {
	s := b[v]
	if s.Name == "" {
		s.Name = defaultNames[v]
	}
	return s
}

// Line picks the next line of a kind for a voice and fills its placeholders.
// In a hard week it prefers the "hard-" version of the kind. Lines rotate by
// a counter kept in the state, so the same line never comes twice in a row
// while the file offers more than one.
func (b Book) Line(st *State, v Voice, kind string, vars map[string]string) string {
	soul := b[v]
	var options []string
	key := kind
	if st.hard() {
		if o := soul.Lines["hard-"+kind]; len(o) > 0 {
			options, key = o, "hard-"+kind
		}
	}
	if len(options) == 0 {
		options = soul.Lines[kind]
	}
	text := fallback[kind]
	if len(options) > 0 {
		rk := string(v) + "/" + key
		text = options[st.Rotation[rk]%len(options)]
		st.Rotation[rk]++
	}
	for k, val := range vars {
		text = strings.ReplaceAll(text, "{"+k+"}", val)
	}
	return text
}
