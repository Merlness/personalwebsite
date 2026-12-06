package claudia

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// These tests pin what the bot does when another writer (the phone app, a
// routine, another Claude session) saves a file between the bot's read and
// the bot's write. The bot's edit is applied again on top of the new content,
// so both changes are in the file. Nothing another writer saved is replaced
// by content the bot computed from an older read.

func TestCaptureKeepsAnEntryThePhoneAddedBetweenTheBotsReadAndItsWrite(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.clock = at(14, 5)
	f.sorter.route = Route{Kind: KindCapture}
	f.files.files[pathInbox] = "# Inbox\n\n## Unprocessed\n\n- [ ] old\n"
	// The capture app on the phone saves its own entry after the bot read the
	// inbox and before the bot's write lands.
	phoneEntry := "- [ ] id: 20261204-140459-buy-eggs | Captured: 2026-12-04 14:04 | Source: capture | Raw: buy eggs"
	raced := false
	f.files.beforeWrite = func(path string) {
		if path == pathInbox && !raced {
			raced = true
			f.files.files[pathInbox] = "# Inbox\n\n## Unprocessed\n\n" + phoneEntry + "\n\n- [ ] old\n"
		}
	}

	f.svc.HandleMessage(context.Background(), In{Text: "call the landlord Friday"})

	if !raced {
		t.Fatal("the test did not stage the phone's write")
	}
	botEntry := "- [ ] id: 20261204-140500-call-the-landlord | Captured: 2026-12-04 14:05 | Source: discord | Raw: call the landlord Friday"
	want := "# Inbox\n\n## Unprocessed\n\n" + botEntry + "\n\n" + phoneEntry + "\n\n- [ ] old\n"
	if got := f.files.files[pathInbox]; got != want {
		t.Errorf("the inbox must hold the phone's entry and the bot's entry, once each:\n got %q\nwant %q", got, want)
	}
	if st := f.state(t); len(st.Unsaved) != 0 {
		t.Errorf("the capture was parked instead of filed: %v", st.Unsaved)
	}
}

func TestCaptureLandsAfterThreeOtherWritesInARow(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.clock = at(14, 5)
	f.sorter.route = Route{Kind: KindCapture}
	f.files.files[pathInbox] = "# Inbox\n\n## Unprocessed\n\n- [ ] old\n"
	// The phone saves three times in a row, each time right before a write
	// of the bot lands. The bot's fourth try finds the file at rest.
	theirWrites := 0
	f.files.beforeWrite = func(path string) {
		if path == pathInbox && theirWrites < 3 {
			theirWrites++
			f.files.files[pathInbox] += fmt.Sprintf("- [ ] from the phone %d\n", theirWrites)
		}
	}

	f.svc.HandleMessage(context.Background(), In{Text: "call the landlord Friday"})

	if theirWrites != 3 {
		t.Fatalf("the other writer got in %d time(s), want 3: the bot stopped trying too early", theirWrites)
	}
	got := f.files.files[pathInbox]
	if !strings.Contains(got, "Raw: call the landlord Friday") {
		t.Errorf("the bot's entry is missing:\n%s", got)
	}
	for i := 1; i <= 3; i++ {
		if !strings.Contains(got, fmt.Sprintf("- [ ] from the phone %d\n", i)) {
			t.Errorf("the phone's entry %d was lost:\n%s", i, got)
		}
	}
	if st := f.state(t); len(st.Unsaved) != 0 {
		t.Errorf("the capture was parked instead of filed: %v", st.Unsaved)
	}
}

func TestContactedLineKeepsALineAnotherSessionAddedBetweenTheBotsReadAndItsWrite(t *testing.T) {
	f := newFixture(t)
	f.files.files[pathContacted] = contactedHeader
	f.tickAt(8, 31)
	f.clock = at(9, 7)
	// A Claude Code session records Logan after the bot read the list and
	// before the bot's line for Tammy lands.
	theirLine := "- 2026-12-04 09:06 | Logan | emailed from Claude Code\n"
	raced := false
	f.files.beforeWrite = func(path string) {
		if path == pathContacted && !raced {
			raced = true
			f.files.files[pathContacted] = contactedHeader + theirLine
		}
	}

	res := f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-04", "m1")
	if res.After == nil {
		t.Fatal("a Sent tap should write the contacted line after the ack")
	}
	res.After(context.Background())

	if !raced {
		t.Fatal("the test did not stage the other session's write")
	}
	want := contactedHeader + theirLine + "- 2026-12-04 09:07 | Tammy Abernethy | sent, tapped Sent in Discord\n"
	if got := f.files.files[pathContacted]; got != want {
		t.Errorf("contacted.md must hold both lines:\n got %q\nwant %q", got, want)
	}
	if st := f.state(t); len(st.UnsavedContacts) != 0 {
		t.Errorf("the line was parked instead of written: %+v", st.UnsavedContacts)
	}
}

// The bot's edit is applied again to the new content, so its once per person
// per day rule sees what the other writer just saved.
func TestContactedLineIsNotDoubledWhenAnotherSessionWritesThePersonFirst(t *testing.T) {
	f := newFixture(t)
	f.files.files[pathContacted] = contactedHeader
	f.tickAt(8, 31)
	f.clock = at(9, 7)
	// Another session records Tammy after the bot read the list and before
	// the bot's own line for Tammy lands.
	theirs := contactedHeader + "- 2026-12-04 09:06 | Tammy Abernethy | emailed from Claude Code\n"
	raced := false
	f.files.beforeWrite = func(path string) {
		if path == pathContacted && !raced {
			raced = true
			f.files.files[pathContacted] = theirs
		}
	}
	botWrites := f.files.puts

	res := f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-04", "m1")
	res.After(context.Background())

	if !raced {
		t.Fatal("the test did not stage the other session's write")
	}
	if got := f.files.files[pathContacted]; got != theirs {
		t.Errorf("contacted.md must keep the other session's line and gain no second one:\n got %q\nwant %q", got, theirs)
	}
	if f.files.puts != botWrites {
		t.Errorf("the bot wrote %d time(s), want none", f.files.puts-botWrites)
	}
	if st := f.state(t); len(st.UnsavedContacts) != 0 {
		t.Errorf("a line that is already in the file was parked: %+v", st.UnsavedContacts)
	}
}

func TestFullTapLeavesAnAppEntryThatLandedBetweenTheBotsReadAndItsWrite(t *testing.T) {
	f := planFixture(t)
	ledger := "# Workout Ledger\n\n## 2026-11-12 | Day 2: Deceleration\n\nOld entry.\n"
	f.files.files[pathWorkoutLedger] = ledger
	f.tickAt(8, 31)
	f.clock = at(17, 52)
	// The app logs today's session, with loads, after the bot read the ledger
	// and before the bot's attendance entry lands.
	app := ledger + "\n## 2026-12-04 | Day 1: Absolute Force\n\n| Chest Press | 3 x 10 | 130 lb |\n"
	raced := false
	f.files.beforeWrite = func(path string) {
		if path == pathWorkoutLedger && !raced {
			raced = true
			f.files.files[pathWorkoutLedger] = app
		}
	}

	res := f.svc.HandleButton(context.Background(), "workout:full:2026-12-04", "m2")
	if res.After == nil {
		t.Fatal("a full tap should write the ledger after the ack")
	}
	res.After(context.Background())

	if !raced {
		t.Fatal("the test did not stage the app's write")
	}
	if got := f.files.files[pathWorkoutLedger]; got != app {
		t.Errorf("the tap wrote over the entry the app made:\n got %q\nwant %q", got, app)
	}
	if st := f.state(t); len(st.Unsaved) != 0 {
		t.Errorf("the session was parked: %v", st.Unsaved)
	}
}

func TestNewPersonNoteDoesNotReplaceAFileCreatedBetweenTheBotsReadAndItsWrite(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.clock = at(14, 5)
	f.sorter.route = Route{Kind: KindPerson, Person: "Jesse Huston"}
	// Another session creates Jesse's file after the bot found none and before
	// the bot's own new file lands.
	theirs := "---\ntags: [person]\nname: Jesse Huston\nemail: [jesse@example.com]\n---\n\n# Jesse Huston\n\n## Context\n\nMet at the Tech Council mixer.\n\n## Log\n- 2026-12-04 (Claude Code) Sent the intro email.\n"
	raced := false
	f.files.beforeWrite = func(path string) {
		if path == "people/jesse-huston.md" && !raced {
			raced = true
			f.files.files["people/jesse-huston.md"] = theirs
		}
	}

	f.svc.HandleMessage(context.Background(), In{Text: "Jesse wants the deck by Friday."})

	if !raced {
		t.Fatal("the test did not stage the other session's write")
	}
	want := theirs + "- 2026-12-04 (Discord) Jesse wants the deck by Friday.\n"
	if got := f.files.files["people/jesse-huston.md"]; got != want {
		t.Errorf("the note must be added to the file the other session created:\n got %q\nwant %q", got, want)
	}
}

func TestACaptureThatKeepsLosingTheRaceIsParkedThenFiled(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31)
	f.clock = at(14, 5)
	f.sorter.route = Route{Kind: KindCapture}
	f.files.files[pathInbox] = "# Inbox\n\n## Unprocessed\n\n- [ ] old\n"
	// A writer that commits before every one of the bot's writes.
	busy, theirWrites := true, 0
	f.files.beforeWrite = func(path string) {
		if path == pathInbox && busy {
			theirWrites++
			f.files.files[pathInbox] += fmt.Sprintf("- [ ] from the phone %d\n", theirWrites)
		}
	}

	f.svc.HandleMessage(context.Background(), In{Text: "call the landlord Friday"})

	if theirWrites == 0 {
		t.Fatal("the test did not stage the other writer")
	}
	if strings.Contains(f.files.files[pathInbox], "landlord") {
		t.Fatalf("the bot's write replaced a newer file:\n%s", f.files.files[pathInbox])
	}
	// The words are not lost: they wait on the local volume, like in an outage.
	if st := f.state(t); len(st.Unsaved) != 1 || !strings.Contains(st.Unsaved[0], "call the landlord Friday") {
		t.Fatalf("unsaved = %v, want the capture parked", st.Unsaved)
	}

	// The other writer goes quiet, and the next tick files the capture.
	busy = false
	f.tickAt(14, 7)

	got := f.files.files[pathInbox]
	if !strings.Contains(got, "Raw: call the landlord Friday") {
		t.Errorf("the parked capture was not filed:\n%s", got)
	}
	for i := 1; i <= theirWrites; i++ {
		if !strings.Contains(got, fmt.Sprintf("- [ ] from the phone %d\n", i)) {
			t.Errorf("the other writer's entry %d was lost:\n%s", i, got)
		}
	}
	if st := f.state(t); len(st.Unsaved) != 0 {
		t.Errorf("unsaved not cleared: %v", st.Unsaved)
	}
}
