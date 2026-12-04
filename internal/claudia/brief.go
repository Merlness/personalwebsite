package claudia

import (
	"regexp"
	"strings"
)

// Person is one name from the morning brief's Today list.
type Person struct {
	Name string
	Note string
}

var (
	briefDateRE = regexp.MustCompile(`(?m)^Date:\s*(\d{4}-\d{2}-\d{2})`)
	// "1. **Tammy Abernethy** — new draft, ..." The separator after the name
	// varies (em dash, hyphen, colon), so it is optional.
	briefItemRE = regexp.MustCompile(`^\d+\.\s+\*\*(.+?)\*\*\s*[—–:-]?\s*(.*)$`)
)

// ParseBrief pulls the date and the Today list out of pulse/daily-brief.md,
// which the cloud morning run writes. The list is the day's chase queue.
func ParseBrief(md string) (date string, people []Person) {
	if m := briefDateRE.FindStringSubmatch(md); m != nil {
		date = m[1]
	}
	in := false
	for _, line := range strings.Split(md, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "## ") {
			in = strings.EqualFold(strings.TrimSpace(t[3:]), "today")
			continue
		}
		if !in {
			continue
		}
		if m := briefItemRE.FindStringSubmatch(t); m != nil {
			people = append(people, Person{Name: strings.TrimSpace(m[1]), Note: strings.TrimSpace(m[2])})
		}
	}
	return date, people
}
