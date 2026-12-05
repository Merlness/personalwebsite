package claudia

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Command is a fixed phrase the bot understands with no model call.
type Command struct {
	Kind  string
	Start int       // job mode: minutes after midnight
	End   int       // job mode: minutes after midnight
	Until time.Time // quiet: when messages resume
}

const (
	CmdHardOn  = "hard-on"
	CmdHardOff = "hard-off"
	CmdJob     = "job"
	CmdFounder = "founder"
	CmdQuiet   = "quiet"
	CmdWake    = "wake"
	CmdScore   = "score"
	CmdNow     = "now"
	CmdHelp    = "help"
)

var (
	jobRE        = regexp.MustCompile(`^job mode\s+(\d{1,2})(?::(\d{2}))?\s*(am|pm)?\s*(?:to|-)\s*(\d{1,2})(?::(\d{2}))?\s*(am|pm)?$`)
	quietForRE   = regexp.MustCompile(`^quiet\s+(?:for\s+)?(\d{1,3})\s*(h|hr|hrs|hour|hours|m|min|mins|minute|minutes)$`)
	quietUntilRE = regexp.MustCompile(`^quiet until\s+(\d{1,2})(?::(\d{2}))?\s*(am|pm)?$`)
)

const maxQuiet = 12 * time.Hour

// ParseCommand recognizes the mode and quiet phrases, the count, and "now".
// Anything else is not a command and goes to the sorter.
func ParseCommand(text string, now time.Time) (Command, bool) {
	t := strings.ToLower(strings.TrimSpace(text))
	// A phone keyboard types a curly apostrophe, and a question ends in "?".
	t = strings.ReplaceAll(t, "\u2019", "'")
	t = strings.TrimRight(t, ".!?")
	t = strings.Join(strings.Fields(t), " ")

	switch t {
	case "hard week", "hard week on":
		return Command{Kind: CmdHardOn}, true
	case "end hard week", "hard week off", "normal week":
		return Command{Kind: CmdHardOff}, true
	case "founder mode":
		return Command{Kind: CmdFounder}, true
	case "wake", "unquiet", "quiet off":
		return Command{Kind: CmdWake}, true
	case "score", "status":
		return Command{Kind: CmdScore}, true
	case "now", "next", "what now", "whats next", "what's next":
		return Command{Kind: CmdNow}, true
	case "help":
		return Command{Kind: CmdHelp}, true
	}

	if m := jobRE.FindStringSubmatch(t); m != nil {
		start, ok1 := clockMinutes(m[1], m[2], m[3])
		end, ok2 := clockMinutes(m[4], m[5], m[6])
		if !ok1 || !ok2 {
			return Command{}, false
		}
		// "8 to 5" means 8 AM to 5 PM: an end at or before the start, with
		// no am/pm given, is in the afternoon.
		if end <= start && m[6] == "" && end+12*60 <= 24*60 {
			end += 12 * 60
		}
		if end <= start {
			return Command{}, false
		}
		return Command{Kind: CmdJob, Start: start, End: end}, true
	}

	if m := quietForRE.FindStringSubmatch(t); m != nil {
		n, _ := strconv.Atoi(m[1])
		d := time.Duration(n) * time.Minute
		if strings.HasPrefix(m[2], "h") {
			d = time.Duration(n) * time.Hour
		}
		if d <= 0 {
			return Command{}, false
		}
		return Command{Kind: CmdQuiet, Until: now.Add(min(d, maxQuiet))}, true
	}

	if m := quietUntilRE.FindStringSubmatch(t); m != nil {
		mins, ok := clockMinutes(m[1], m[2], m[3])
		if !ok {
			return Command{}, false
		}
		local := now.In(Phoenix)
		midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, Phoenix)
		until := midnight.Add(time.Duration(mins) * time.Minute)
		// "quiet until 3" said at 1 PM means 3 PM, not 3 AM tomorrow.
		if !until.After(now) && m[3] == "" && mins < 12*60 {
			until = until.Add(12 * time.Hour)
		}
		if !until.After(now) {
			until = until.Add(24 * time.Hour)
		}
		if until.Sub(now) > maxQuiet {
			until = now.Add(maxQuiet)
		}
		return Command{Kind: CmdQuiet, Until: until}, true
	}
	return Command{}, false
}

func clockMinutes(h, m, ampm string) (int, bool) {
	hour, err := strconv.Atoi(h)
	if err != nil || hour > 23 {
		return 0, false
	}
	minute := 0
	if m != "" {
		minute, err = strconv.Atoi(m)
		if err != nil || minute > 59 {
			return 0, false
		}
	}
	switch ampm {
	case "am":
		if hour < 1 || hour > 12 {
			return 0, false
		}
		hour %= 12
	case "pm":
		if hour < 1 || hour > 12 {
			return 0, false
		}
		hour = hour%12 + 12
	}
	return hour*60 + minute, true
}

// clock renders minutes after midnight the way Merl writes times: "8", "5:30".
func clock(mins int) string {
	h, m := mins/60, mins%60
	suffix := "AM"
	if h >= 12 {
		suffix = "PM"
	}
	h12 := h % 12
	if h12 == 0 {
		h12 = 12
	}
	if m == 0 {
		return strconv.Itoa(h12) + " " + suffix
	}
	return strconv.Itoa(h12) + ":" + pad2(m) + " " + suffix
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}
