package claudia

import (
	"regexp"
	"strconv"
	"strings"
)

// ThreadInfo is one row of pulse/threads.md, the morning run's ledger of
// who Merl owes a reply. It gives the bare names in the daily brief their
// reason: who the person is and what he owes them.
type ThreadInfo struct {
	Org     string
	Ask     string
	Days    string
	DraftID string
	Thread  string // Gmail thread id, hex

	fromIOwe bool
}

var (
	threadIDRE = regexp.MustCompile("thread `([0-9a-f]{12,20})`")
	draftIDRE  = regexp.MustCompile(`\br-?\d{6,}\b`)
	hexRE      = regexp.MustCompile(`^[0-9a-f]{12,20}$`)
)

// ParseThreads reads the ledger tables. A name can appear more than once;
// the "I owe" section wins, and within a section the first row wins.
func ParseThreads(md string) map[string]ThreadInfo {
	out := map[string]ThreadInfo{}
	section := ""
	for _, line := range strings.Split(md, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "## ") {
			section = strings.ToLower(strings.TrimSpace(t[3:]))
			continue
		}
		if !strings.HasPrefix(t, "| ") || strings.HasPrefix(t, "| Person") || strings.HasPrefix(t, "|---") {
			continue
		}
		cells := strings.Split(strings.Trim(t, "|"), "|")
		if len(cells) < 9 {
			continue
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		slug := Slug(cells[0])
		if slug == "" {
			continue
		}
		prev, seen := out[slug]
		if seen && (prev.fromIOwe || section != "i owe") {
			continue
		}
		info := ThreadInfo{Org: cells[1], Ask: cells[3], Days: cells[5], fromIOwe: section == "i owe"}
		if strings.HasPrefix(strings.ToLower(cells[6]), "yes") {
			info.DraftID = draftIDRE.FindString(cells[6])
		}
		if m := threadIDRE.FindStringSubmatch(strings.Join(cells[6:], " ")); m != nil {
			info.Thread = m[1]
		}
		out[slug] = info
	}
	return out
}

// gmailAccount is the mailbox the morning run drafts into.
const gmailAccount = "merl@bennusystems.com"

// GmailLink opens the thread, and with a known draft id, the draft itself,
// in the right Gmail account. Empty when the ledger has no thread id.
func GmailLink(info ThreadInfo) string {
	if !hexRE.MatchString(info.Thread) {
		return ""
	}
	base := "https://mail.google.com/mail/?authuser=" + gmailAccount
	if info.DraftID != "" {
		if dec, err := strconv.ParseUint(info.Thread, 16, 64); err == nil {
			return base + "#all?compose=thread-f:" + strconv.FormatUint(dec, 10) + "%2Bmsg-a:" + info.DraftID
		}
	}
	return base + "#all/" + info.Thread
}

// reason is the one line shown under a name: who they are and what is owed.
func reason(c ChaseItem, n int) string {
	var parts []string
	if c.Org != "" {
		parts = append(parts, c.Org)
	}
	switch {
	case c.Ask != "":
		parts = append(parts, c.Ask)
	case c.Note != "":
		parts = append(parts, c.Note)
	}
	return clip(strings.Join(parts, ": "), n)
}

// Enrich adds the ledger's reason and Gmail link to today's list. A link
// that came from the brief stays when the ledger has none.
func Enrich(chase []ChaseItem, threads map[string]ThreadInfo) {
	for i := range chase {
		info, ok := threads[Slug(chase[i].Name)]
		if !ok {
			continue
		}
		chase[i].Org = info.Org
		chase[i].Ask = info.Ask
		// The ledger's link opens the draft itself; the brief's link is the
		// fallback when the ledger has no thread id.
		if link := GmailLink(info); link != "" {
			chase[i].Link = link
		}
	}
}
