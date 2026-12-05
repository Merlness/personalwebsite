package claudia

import (
	"regexp"
	"strings"
)

// Person is one name from the morning brief's Today list.
type Person struct {
	Name string
	Note string
	// Link is the Gmail link the morning run put at the end of the pick
	// line. Only https://mail.google.com/ links are kept.
	Link string
}

// Brief is what the bot reads from pulse/daily-brief.md.
type Brief struct {
	Date   string
	People []Person
	// Workout and Money are the first non-empty line under "## Workout" and
	// "## Money". Empty when the brief has no such section.
	Workout string
	Money   string
}

var (
	briefDateRE = regexp.MustCompile(`(?m)^Date:\s*(\d{4}-\d{2}-\d{2})`)
	// "1. **Tammy Abernethy** — new draft, ..." The separator after the name
	// varies (em dash, hyphen, colon), so it is optional.
	briefItemRE = regexp.MustCompile(`^\d+\.\s+\*\*(.+?)\*\*\s*[—–:-]?\s*(.*)$`)
	// A markdown link at the very end of a pick line: "[Gmail](https://...)".
	trailingLinkRE = regexp.MustCompile(`\s*\[[^\]]*\]\(\s*(\S+?)\s*\)\s*$`)
)

const gmailPrefix = "https://mail.google.com/"

// ParseBrief pulls the date, the Today list, and the Workout and Money lines
// out of pulse/daily-brief.md, which the cloud morning run writes. The list
// is the day's chase queue. A brief from before the Workout and Money
// sections existed parses as before, with those two fields empty.
func ParseBrief(md string) Brief {
	var b Brief
	if m := briefDateRE.FindStringSubmatch(md); m != nil {
		b.Date = m[1]
	}
	section := ""
	for _, line := range strings.Split(md, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "## ") {
			section = strings.ToLower(strings.TrimSpace(t[3:]))
			continue
		}
		switch section {
		case "today":
			if m := briefItemRE.FindStringSubmatch(t); m != nil {
				b.People = append(b.People, pickPerson(m[1], m[2]))
			}
		case "workout":
			if b.Workout == "" {
				b.Workout = firstLine(t)
			}
		case "money":
			if b.Money == "" {
				b.Money = firstLine(t)
			}
		}
	}
	return b
}

// pickPerson strips a trailing link from the note and keeps it as the
// person's link when it points at Gmail.
func pickPerson(name, note string) Person {
	p := Person{Name: strings.TrimSpace(name)}
	if m := trailingLinkRE.FindStringSubmatchIndex(note); m != nil {
		url := note[m[2]:m[3]]
		note = note[:m[0]]
		if strings.HasPrefix(url, gmailPrefix) {
			p.Link = url
		}
	}
	p.Note = strings.TrimSpace(note)
	return p
}

// firstLine returns a content line with any list marker removed, or "" for
// a blank line or a sub-heading.
func firstLine(t string) string {
	if t == "" || strings.HasPrefix(t, "#") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(t, "- "), "* "))
}
