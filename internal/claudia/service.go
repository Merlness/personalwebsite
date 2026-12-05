package claudia

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"
)

// Sender delivers one message as a voice and returns the id of the message
// it created, so a later reply to it can be recognized.
type Sender interface {
	Send(ctx context.Context, o Outgoing, soul Soul) (id string, err error)
}

// In is one message from Merl.
type In struct {
	Text   string
	Images []Image
	// ImagesSkipped counts attachments the adapter did not pass along (too
	// large, not an image), so the stored note can say so.
	ImagesSkipped int
	// ReplyTo is the id of the bot message this one replies to, if any.
	ReplyTo string
}

// DefaultMaxCalls caps model calls per day. At the sorter's size this is a
// few cents; past it, messages still land in the inbox, unsorted.
const DefaultMaxCalls = 80

const bookTTL = 30 * time.Minute

type Service struct {
	Files  Files
	Store  StateStore
	Out    Sender
	Sorter Sorter // nil means every message goes to the inbox unsorted
	// Now overrides the clock in tests.
	Now      func() time.Time
	MaxCalls int

	mu sync.Mutex // guards the state load-modify-save cycle

	bookMu sync.Mutex
	book   Book
	bookAt time.Time
	why    []string // Merl's why lines, refreshed with the book
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) maxCalls() int {
	if s.MaxCalls > 0 {
		return s.MaxCalls
	}
	return DefaultMaxCalls
}

// withState runs fn on the loaded state and saves the result.
func (s *Service) withState(fn func(*State)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.Store.Load()
	if err != nil {
		return fmt.Errorf("load state: %w", err)
	}
	fn(st)
	if err := s.Store.Save(st); err != nil {
		return fmt.Errorf("save state: %w", err)
	}
	return nil
}

// loadBook returns the three soul files, refetched every half hour so an
// edit Merl makes shows up without a deploy. It refreshes the why lines too. A failed fetch keeps the last
// good copy; with none, the built-in plain lines carry the bot.
func (s *Service) loadBook(ctx context.Context) Book {
	s.bookMu.Lock()
	defer s.bookMu.Unlock()
	now := s.now()
	if s.book != nil && now.Sub(s.bookAt) < bookTTL {
		return s.book
	}
	book := Book{}
	for _, v := range []Voice{Claudia, Arnold, Newton} {
		md, err := s.Files.Get(ctx, dirSouls+"/"+string(v)+".md")
		if err != nil {
			if !notFound(err) {
				log.Printf("claudia: soul %s: %v", v, err)
			}
			if s.book != nil {
				book[v] = s.book[v]
			}
			continue
		}
		book[v] = ParseSoul(md)
	}
	// Merl's why lines load on the same clock. A missing file means none; a
	// failed fetch keeps the last good copy.
	switch md, err := s.Files.Get(ctx, pathWhy); {
	case err == nil:
		s.why = ParseWhy(md)
	case notFound(err):
		s.why = nil
	default:
		log.Printf("claudia: why lines: %v", err)
	}
	s.book, s.bookAt = book, now
	return book
}

// whyLines returns the why lines from the last loadBook.
func (s *Service) whyLines() []string {
	s.bookMu.Lock()
	defer s.bookMu.Unlock()
	return s.why
}

func (s *Service) send(ctx context.Context, o Outgoing, book Book) string {
	id, err := s.Out.Send(ctx, o, book.soul(o.Voice))
	if err != nil {
		log.Printf("claudia: send %s: %v", o.Voice, err)
		return ""
	}
	return id
}

// say sends one soul line from a voice to #casa.
func (s *Service) say(ctx context.Context, book Book, v Voice, kind string, vars map[string]string) {
	var text string
	if err := s.withState(func(st *State) { text = book.Line(st, v, kind, vars) }); err != nil {
		log.Printf("claudia: %v", err)
		text = fallback[kind]
	}
	s.send(ctx, Outgoing{Voice: v, Channel: ChannelCasa, Text: text}, book)
}

// Tick is the scheduler's heartbeat. It rolls the day, loads the morning
// brief, retries parked captures, and sends whatever is due.
func (s *Service) Tick(ctx context.Context) {
	now := s.now()
	book := s.loadBook(ctx)
	why := s.whyLines()

	var closed []DayScore
	var needBrief bool
	var parked []string
	var parkedContacts []ContactLine
	err := s.withState(func(st *State) {
		if d, ok := RollDay(st, now); ok {
			closed = append(closed, d)
		}
		m := minutesOf(now)
		needBrief = !st.ChaseLoaded && m >= 8*60 && m < dayEnd && now.Sub(st.BriefTried) >= 10*time.Minute
		if needBrief {
			st.BriefTried = now
		}
		parked = append(parked, st.Unsaved...)
		parkedContacts = append(parkedContacts, st.UnsavedContacts...)
	})
	if err != nil {
		log.Printf("claudia: tick: %v", err)
		return
	}

	for _, d := range closed {
		if err := fileScore(ctx, s.Files, d, now); err != nil {
			log.Printf("claudia: score line %s: %v", d.Day, err)
		}
	}
	s.retryParked(ctx, parked, now)
	s.retryContacts(ctx, parkedContacts)

	if needBrief {
		md, err := s.Files.Get(ctx, pathBrief)
		if err != nil {
			log.Printf("claudia: brief: %v", err)
		} else if b := ParseBrief(md); b.Date == dayOf(now) {
			if err := s.withState(func(st *State) {
				SetChase(st, b.People)
				st.WorkoutPlan, st.MoneyAction = b.Workout, b.Money
			}); err != nil {
				log.Printf("claudia: %v", err)
			}
		}
	}
	s.enrich(ctx)
	s.readContacted(ctx, now)

	var due []Outgoing
	if err := s.withState(func(st *State) {
		due = Due(st, now, book, why)
		for _, o := range due {
			if o.Slot != SlotNight {
				continue
			}
			due = append(due, Outgoing{Voice: Claudia, Channel: ChannelScore, Text: "**" + st.Day + "**\n" + ScoreText(st)})
			if now.In(Phoenix).Weekday() == time.Friday {
				due = append(due, Outgoing{Voice: Claudia, Channel: ChannelScore, Text: "**Friday page**\n" + WeekPage(st)})
			}
			break
		}
	}); err != nil {
		log.Printf("claudia: tick: %v", err)
		return
	}

	for _, o := range due {
		id := s.send(ctx, o, book)
		if id == "" && o.Slot != "" {
			// Not delivered: let the slot fire again inside its window.
			_ = s.withState(func(st *State) { delete(st.Fired, o.Slot) })
			continue
		}
		if o.Pending != "" && id != "" {
			_ = s.withState(func(st *State) { st.Pending[id] = Pending{Kind: o.Pending, Day: st.Day} })
		}
	}
}

// enrich adds the ledger's reasons and Gmail links to today's list, once a
// day. A failed read is retried on a later tick.
func (s *Service) enrich(ctx context.Context) {
	var need bool
	_ = s.withState(func(st *State) { need = st.ChaseLoaded && !st.Enriched && len(st.Chase) > 0 })
	if !need {
		return
	}
	ledger, err := s.Files.Get(ctx, pathThreads)
	if err != nil {
		log.Printf("claudia: thread ledger: %v", err)
		return
	}
	threads := ParseThreads(ledger)
	_ = s.withState(func(st *State) {
		Enrich(st.Chase, threads)
		st.Enriched = true
	})
}

// contactedEvery is how often the shared "already handled" list is read.
const contactedEvery = 5 * time.Minute

// readContacted marks people as sent when another session, a routine, or
// Merl by hand wrote them into pulse/contacted.md today, so the bot never
// chases someone who was already reached.
func (s *Service) readContacted(ctx context.Context, now time.Time) {
	var due bool
	_ = s.withState(func(st *State) {
		due = st.ChaseLoaded && len(st.openChase()) > 0 && now.Sub(st.ContactedRead) >= contactedEvery
		if due {
			st.ContactedRead = now
		}
	})
	if !due {
		return
	}
	md, err := s.Files.Get(ctx, pathContacted)
	if err != nil {
		if !notFound(err) {
			log.Printf("claudia: contacted list: %v", err)
		}
		return
	}
	contacts := ParseContacted(md, dayOf(now))
	if len(contacts) == 0 {
		return
	}
	_ = s.withState(func(st *State) {
		for _, c := range contacts {
			if i := MatchChase(st.Chase, c.Name); i >= 0 {
				st.Chase[i].Status = ChaseSent
				if c.Skipped {
					st.Chase[i].Status = ChaseSkipped
				}
				st.Chase[i].Reason = clip(strings.TrimSpace("handled elsewhere. "+c.Note), 200)
				log.Printf("claudia: %s marked %s from the contacted list", st.Chase[i].Name, st.Chase[i].Status)
			}
		}
		if len(st.openChase()) == 0 {
			st.AllDoneSaid = true
		}
	})
}

// retryParked files captures that could not reach GitHub earlier.
func (s *Service) retryParked(ctx context.Context, parked []string, now time.Time) {
	for _, text := range parked {
		if err := fileInbox(ctx, s.Files, text, now); err != nil {
			return // still down; keep them all for the next tick
		}
		_ = s.withState(func(st *State) {
			for i, u := range st.Unsaved {
				if u == text {
					st.Unsaved = append(st.Unsaved[:i], st.Unsaved[i+1:]...)
					break
				}
			}
		})
	}
}

// writeContact appends one line to pulse/contacted.md. When GitHub fails,
// the line waits on the local volume and Tick writes it later; the tap or
// the message that caused it has already counted.
func (s *Service) writeContact(ctx context.Context, c ContactLine) {
	if err := fileContacted(ctx, s.Files, c); err != nil {
		log.Printf("claudia: contacted line for %s parked: %v", c.Name, err)
		_ = s.withState(func(st *State) { st.UnsavedContacts = append(st.UnsavedContacts, c) })
	}
}

// retryContacts writes contacted lines that could not reach GitHub earlier.
func (s *Service) retryContacts(ctx context.Context, parked []ContactLine) {
	for _, c := range parked {
		if err := fileContacted(ctx, s.Files, c); err != nil {
			return // still down; keep them all for the next tick
		}
		_ = s.withState(func(st *State) {
			for i, u := range st.UnsavedContacts {
				if u == c {
					st.UnsavedContacts = append(st.UnsavedContacts[:i], st.UnsavedContacts[i+1:]...)
					break
				}
			}
		})
	}
}

const shortRetiredNote = "Only a full session counts now. Tap Done: full or Not today."

// writeLedger records a full session in pulse/workout-ledger.md. A tap
// records attendance only: loads and pain come from Merl's reply or the app
// card, never from the bot. When GitHub fails, the session goes to the
// parked captures, which reach the inbox once it is back.
func (s *Service) writeLedger(ctx context.Context, plan string, now time.Time) {
	label := LedgerLabel(plan, "")
	if label == "Workout" {
		if md, err := s.Files.Get(ctx, pathTodayWorkout); err == nil {
			label = LedgerLabel("", md)
		}
	}
	if err := fileLedger(ctx, s.Files, label, now); err != nil {
		log.Printf("claudia: workout ledger: %v", err)
		text := fmt.Sprintf("Workout: %s, full session, Discord tap at %s. The ledger write failed.", label, now.In(Phoenix).Format("2006-01-02 15:04"))
		_ = s.withState(func(st *State) { st.Unsaved = append(st.Unsaved, text) })
	}
}

// park keeps a message on the local volume when its file write failed, so
// Merl's words survive a GitHub outage. Tick files it to the inbox later.
func (s *Service) park(ctx context.Context, book Book, text string, cause error) {
	log.Printf("claudia: parked a capture: %v", cause)
	_ = s.withState(func(st *State) { st.Unsaved = append(st.Unsaved, text) })
	s.say(ctx, book, Claudia, "parked", nil)
}

// HandleMessage takes one message from Merl in #casa.
func (s *Service) HandleMessage(ctx context.Context, in In) {
	now := s.now()
	book := s.loadBook(ctx)
	text := strings.TrimSpace(in.Text)
	hasImages := len(in.Images) > 0 || in.ImagesSkipped > 0

	if !hasImages {
		if cmd, ok := ParseCommand(text, now); ok {
			s.applyCommand(ctx, book, cmd, now)
			return
		}
	}
	if text == "" && !hasImages {
		return
	}

	var pend Pending
	var havePend bool
	_ = s.withState(func(st *State) {
		if in.ReplyTo != "" {
			pend, havePend = st.Pending[in.ReplyTo]
		}
	})
	if havePend && !hasImages && text != "" {
		s.handleReply(ctx, book, pend, text, now)
		return
	}
	s.sortAndFile(ctx, book, in, text, now)
}

var noWords = map[string]bool{"no": true, "nothing": true, "nada": true, "none": true, "zero": true, "0": true, "nope": true}

func (s *Service) handleReply(ctx context.Context, book Book, pend Pending, text string, now time.Time) {
	switch pend.Kind {
	case PendingNight:
		if err := fileLog(ctx, s.Files, pathDailyLines, "Daily Lines", "daily-lines", text, now); err != nil {
			s.park(ctx, book, "Daily lines: "+text, err)
			return
		}
		_ = s.withState(func(st *State) { st.Lines = true })
		s.say(ctx, book, Claudia, "lines-filed", nil)

	case PendingMoney:
		if noWords[strings.ToLower(strings.TrimRight(text, ".! "))] {
			_ = s.withState(func(st *State) {
				if st.Money == "" {
					st.Money = "no"
				}
			})
			s.say(ctx, book, Newton, "money-no", nil)
			return
		}
		if err := fileLog(ctx, s.Files, pathMoneyLog, "Money Log", "money-log", text, now); err != nil {
			s.park(ctx, book, "Money: "+text, err)
			return
		}
		_ = s.withState(func(st *State) { st.Money = "yes" })
		s.say(ctx, book, Newton, "money-filed", nil)

	case PendingWorkout:
		if err := fileWorkout(ctx, s.Files, text, now); err != nil {
			s.park(ctx, book, "Workout: "+text, err)
			return
		}
		_ = s.withState(func(st *State) {
			if st.Workout == "" {
				st.Workout = "full"
			}
		})
		s.say(ctx, book, Arnold, "workout-filed", nil)
	}
}

func (s *Service) sortAndFile(ctx context.Context, book Book, in In, text string, now time.Time) {
	raw := text
	unread := len(in.Images) + in.ImagesSkipped

	// toInbox is the path for anything the sorter did not place.
	toInbox := func(kind string, vars map[string]string) {
		stored := raw
		if unread > 0 {
			stored = strings.TrimSpace(stored + fmt.Sprintf(" [%d image(s) attached in Discord, not read]", unread))
		}
		if err := fileInbox(ctx, s.Files, stored, now); err != nil {
			s.park(ctx, book, stored, err)
			return
		}
		s.say(ctx, book, Claudia, kind, vars)
	}

	if s.Sorter == nil {
		toInbox("inbox", nil)
		return
	}
	var over bool
	var chase []ChaseItem
	_ = s.withState(func(st *State) {
		over = st.Calls >= s.maxCalls()
		if !over {
			st.Calls++
		}
		chase = append(chase, st.Chase...)
	})
	if over {
		toInbox("budget", nil)
		return
	}

	route, err := s.Sorter.Sort(ctx, text, in.Images)
	if err != nil {
		log.Printf("claudia: %v", err)
		toInbox("inbox", nil)
		return
	}
	if len(in.Images) > 0 {
		unread = in.ImagesSkipped
		if t := strings.TrimSpace(route.Text); t != "" {
			raw = strings.TrimSpace(raw + " [from screenshot: " + t + "]")
		}
	}

	switch route.Kind {
	case KindPerson:
		if strings.TrimSpace(route.Person) == "" {
			toInbox("inbox", nil)
			return
		}
		existing, err := s.Files.List(ctx, dirPeople)
		if err != nil {
			existing = nil // no people folder yet
		}
		who := ResolvePerson(route.Person, existing, chase)
		if who.Ambiguous {
			toInbox("which", map[string]string{"name": firstName(route.Person)})
			return
		}
		created, err := filePerson(ctx, s.Files, who, raw, now)
		if err != nil {
			s.park(ctx, book, "Note about "+who.Name+": "+raw, err)
			return
		}
		where := who.Name + "'s file"
		if created {
			where += " (new)"
		}
		s.say(ctx, book, Claudia, "filed", map[string]string{"where": where})
		if route.Done {
			// "I emailed Tammy" also answers today's list.
			var marked string
			_ = s.withState(func(st *State) {
				if i := MatchChase(st.Chase, who.Name); i >= 0 {
					st.Chase[i].Status = ChaseSent
					marked = st.Chase[i].Name
				}
			})
			if marked != "" {
				s.say(ctx, book, Claudia, "sent", map[string]string{"name": firstName(marked)})
			}
			name := who.Name
			if marked != "" {
				name = marked
			}
			s.writeContact(ctx, NewContactLine(name, "reached, told Claudia", now))
		}
		if fu := strings.TrimSpace(route.FollowUp); fu != "" {
			if err := fileInbox(ctx, s.Files, "Follow up with "+who.Name+": "+fu, now); err != nil {
				log.Printf("claudia: follow-up capture: %v", err)
				return
			}
			s.say(ctx, book, Claudia, "follow-up", nil)
		}

	case KindWorkout:
		if err := fileWorkout(ctx, s.Files, raw, now); err != nil {
			s.park(ctx, book, "Workout: "+raw, err)
			return
		}
		if route.Done {
			_ = s.withState(func(st *State) {
				if st.Workout == "" {
					st.Workout = "full"
				}
			})
		}
		s.say(ctx, book, Arnold, "workout-filed", nil)

	case KindFood:
		if err := fileLog(ctx, s.Files, pathFoodLog, "Food Log", "food-log", raw, now); err != nil {
			s.park(ctx, book, "Food: "+raw, err)
			return
		}
		s.say(ctx, book, Arnold, "food-filed", nil)

	case KindMoney:
		if err := fileLog(ctx, s.Files, pathMoneyLog, "Money Log", "money-log", raw, now); err != nil {
			s.park(ctx, book, "Money: "+raw, err)
			return
		}
		if route.Done {
			_ = s.withState(func(st *State) { st.Money = "yes" })
		}
		s.say(ctx, book, Newton, "money-filed", nil)

	default:
		toInbox("inbox", nil)
	}
}

const helpText = "Send me anything: a note about a person, a workout, what you ate, a money action, a task, or a screenshot. I file it.\n" +
	"Modes: `hard week`, `end hard week`, `job mode 8 to 5`, `founder mode`.\n" +
	"Quiet: `quiet 2h`, `quiet until 3`, `wake`.\n" +
	"One thing to do: `now`.\n" +
	"Count: `score`."

func (s *Service) applyCommand(ctx context.Context, book Book, cmd Command, now time.Time) {
	switch cmd.Kind {
	case CmdHardOn:
		_ = s.withState(func(st *State) {
			st.Mode.HardUntil = now.In(Phoenix).AddDate(0, 0, 6).Format(dayLayout)
		})
		s.say(ctx, book, Claudia, "hard-on", nil)
	case CmdHardOff:
		_ = s.withState(func(st *State) { st.Mode.HardUntil = "" })
		s.say(ctx, book, Claudia, "hard-off", nil)
	case CmdJob:
		_ = s.withState(func(st *State) {
			st.Mode.Kind, st.Mode.JobStart, st.Mode.JobEnd = ModeJob, cmd.Start, cmd.End
		})
		s.say(ctx, book, Claudia, "job-on", map[string]string{"start": clock(cmd.Start), "end": clock(cmd.End)})
	case CmdFounder:
		_ = s.withState(func(st *State) { st.Mode.Kind, st.Mode.JobStart, st.Mode.JobEnd = ModeFounder, 0, 0 })
		s.say(ctx, book, Claudia, "founder-on", nil)
	case CmdQuiet:
		// The confirmation goes out before the quiet starts.
		s.say(ctx, book, Claudia, "quiet", map[string]string{"until": clock(minutesOf(cmd.Until))})
		_ = s.withState(func(st *State) { st.QuietUntil = cmd.Until })
	case CmdWake:
		_ = s.withState(func(st *State) { st.QuietUntil = time.Time{} })
		s.say(ctx, book, Claudia, "wake", nil)
	case CmdScore:
		var text string
		_ = s.withState(func(st *State) { text = ScoreText(st) })
		s.send(ctx, Outgoing{Voice: Claudia, Channel: ChannelCasa, Text: text}, book)
	case CmdNow:
		s.sendNow(ctx, book, now)
	case CmdHelp:
		s.send(ctx, Outgoing{Voice: Claudia, Channel: ChannelCasa, Text: helpText}, book)
	}
}

// sendNow answers "now" with exactly one thing to do. It reads tasks.md on
// demand; when that read fails, the ladder runs with no tasks, so Merl
// still gets an answer.
func (s *Service) sendNow(ctx context.Context, book Book, now time.Time) {
	var tasks []Task
	if md, err := s.Files.Get(ctx, pathTasks); err != nil {
		log.Printf("claudia: now: tasks: %v", err)
	} else {
		tasks = ParseTasks(md)
	}
	var card NowCard
	if err := s.withState(func(st *State) { card = Now(st, now, tasks) }); err != nil {
		log.Printf("claudia: now: %v", err)
		s.send(ctx, Outgoing{Voice: Claudia, Channel: ChannelCasa, Text: fallback["error"]}, book)
		return
	}
	o := card.Outgoing()
	if id := s.send(ctx, o, book); id != "" && o.Pending != "" {
		_ = s.withState(func(st *State) { st.Pending[id] = Pending{Kind: o.Pending, Day: st.Day} })
	}
}

// ButtonResult is how a tapped message changes.
type ButtonResult struct {
	// Note goes under the message's text. It is one line, or two when a
	// tap on a person also names the next one.
	Note string
	// Rows replaces the message's buttons. Nil removes them.
	Rows [][]Button
	// AskReason means: show the reason box, then call HandleSkip.
	AskReason bool
	// After runs once the tap is acknowledged. Discord wants an answer in
	// three seconds, so file writes and follow-up messages happen here.
	After func(context.Context)
}

const staleNote = "That list is closed."

// HandleButton applies one tap. messageID is the message the button is on.
func (s *Service) HandleButton(ctx context.Context, id, messageID string) ButtonResult {
	tap, ok := ParseTap(id)
	if !ok {
		return ButtonResult{Note: staleNote}
	}
	if tap.Group == "chase" && tap.Action == "skip" {
		var res ButtonResult
		_ = s.withState(func(st *State) {
			switch {
			case tap.Day != st.Day || tap.Index >= len(st.Chase):
				res = ButtonResult{Note: staleNote}
			case st.Chase[tap.Index].Status != ChaseOpen:
				res = answeredResult(st, tap.Index)
			default:
				res = ButtonResult{AskReason: true}
			}
		})
		return res
	}
	return s.applyTap(ctx, tap, messageID, "")
}

// HandleSkip finishes a Skip once Merl has given the reason.
func (s *Service) HandleSkip(ctx context.Context, id, reason string) ButtonResult {
	tap, ok := ParseTap(id)
	if !ok || tap.Group != "chase" || tap.Action != "skip" {
		return ButtonResult{Note: staleNote}
	}
	return s.applyTap(ctx, tap, "", oneLine(reason))
}

func (s *Service) applyTap(ctx context.Context, tap Tap, messageID, reason string) ButtonResult {
	now := s.now()
	book := s.loadBook(ctx)
	var res ButtonResult
	var ledger bool
	var plan string
	var allDone string
	var contact *ContactLine
	var fresh bool

	err := s.withState(func(st *State) {
		if tap.Day != st.Day {
			res = ButtonResult{Note: staleNote}
			return
		}
		switch tap.Group {
		case "chase":
			if tap.Index >= len(st.Chase) {
				res = ButtonResult{Note: staleNote}
				return
			}
			c := &st.Chase[tap.Index]
			if c.Status != ChaseOpen {
				res = answeredResult(st, tap.Index)
				return
			}
			vars := map[string]string{"name": firstName(c.Name)}
			if tap.Action == "sent" {
				c.Status = ChaseSent
				res.Note = book.Line(st, Claudia, "sent", vars)
				line := NewContactLine(c.Name, "sent, tapped Sent in Discord", now)
				contact = &line
			} else {
				c.Status, c.Reason = ChaseSkipped, reason
				res.Note = book.Line(st, Claudia, "skipped", vars)
				how := "skipped"
				if reason != "" {
					res.Note += " Reason: " + clip(reason, 200)
					how += ", " + clip(reason, 200)
				}
				line := NewContactLine(c.Name, how, now)
				contact = &line
			}
			// The message moves on to the next person: their line goes under
			// the note, and their row replaces the buttons.
			res.Note = withNext(st, res.Note)
			res.Rows = ChaseRows(st)
			if len(st.openChase()) == 0 && !st.AllDoneSaid {
				st.AllDoneSaid = true
				allDone = book.Line(st, Claudia, "all-done", nil)
			}

		case "workout":
			if st.Workout != "" {
				res = ButtonResult{Note: "Already answered today."}
				return
			}
			if tap.Action == "short" {
				// A button left on a message from before the change. Only
				// a full session counts, so nothing is recorded and the
				// message gets the current buttons.
				res = ButtonResult{Note: shortRetiredNote, Rows: WorkoutRows(st)}
				return
			}
			st.Workout = tap.Action
			if tap.Action == "full" {
				res.Note = book.Line(st, Arnold, "workout-done", nil)
				ledger, plan = true, st.WorkoutPlan
				if messageID != "" {
					st.Pending[messageID] = Pending{Kind: PendingWorkout, Day: st.Day}
				}
			} else {
				res.Note = book.Line(st, Arnold, "workout-no", nil)
			}

		case "money":
			if st.Money != "" {
				res = ButtonResult{Note: "Already answered today."}
				return
			}
			st.Money = tap.Action
			if tap.Action == "yes" {
				res.Note = book.Line(st, Newton, "money-yes", nil)
				if messageID != "" {
					st.Pending[messageID] = Pending{Kind: PendingMoney, Day: st.Day}
				}
			} else {
				res.Note = book.Line(st, Newton, "money-no", nil)
			}

		case "now":
			// Not now: the item leaves the ladder until tomorrow, this card
			// loses its buttons, and a fresh card goes out as a new message.
			if !slices.Contains(st.NowSkipped, tap.Key) {
				st.NowSkipped = append(st.NowSkipped, tap.Key)
			}
			res.Note = notNowNote
			fresh = true
		}
	})
	if err != nil {
		log.Printf("claudia: tap: %v", err)
		return ButtonResult{Note: fallback["error"]}
	}

	if ledger || allDone != "" || contact != nil || fresh {
		res.After = func(ctx context.Context) {
			if contact != nil {
				s.writeContact(ctx, *contact)
			}
			if ledger {
				s.writeLedger(ctx, plan, now)
			}
			if allDone != "" {
				s.send(ctx, Outgoing{Voice: Claudia, Channel: ChannelCasa, Text: allDone}, book)
			}
			if fresh {
				s.sendNow(ctx, book, now)
			}
		}
	}
	return res
}

// withNext adds the next open person under a tap's note. With nobody open,
// the note stays as it is.
func withNext(st *State, note string) string {
	if next := nextLine(st); next != "" {
		return note + "\n" + next
	}
	return note
}

// answeredResult is the answer to a tap on a person who is already sent or
// skipped. The message shows one person at a time, so it moves on to the
// person who is open now.
func answeredResult(st *State, i int) ButtonResult {
	return ButtonResult{Note: withNext(st, st.Chase[i].Name+" is already answered."), Rows: ChaseRows(st)}
}
