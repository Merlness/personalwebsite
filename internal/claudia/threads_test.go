package claudia

import (
	"context"
	"os"
	"strings"
	"testing"
)

const ledgerFixture = "## I owe\n\n" +
	"| Person | Org | Email | What I owe | Last message | Days silent | Draft exists | Next action | Source |\n" +
	"|---|---|---|---|---|---|---|---|---|\n" +
	"| Thea Winslow | Copper Kettle (financial advisory) | `t@example.com` | She wants a \"Tales With Thea\" recording about the app | 2026-11-04, her note | 30 | yes, unsent, created 2026-11-06 23:26, draft `r-1000000000000000006` | picked | thread `1a0000000000a001` |\n" +
	"| Tessa Aldridge | Juniper Women's Center | `x@example.com` | Schedule a tour in January | 2026-12-03 | 1 | yes, created 2026-12-04, asks her to pick a date | new | thread `1a0000000000a002` |\n" +
	"| Lowell | Lantern Laboratories | `l@example.com` | Reply about his videos | 2026-11-17 | 17 | no |  |  |\n" +
	"\n## They owe me\n\n" +
	"| Person | Org | Email | What they owe | Last message | Days silent | Draft exists | Next action | Source |\n" +
	"|---|---|---|---|---|---|---|---|---|\n" +
	"| Thea Winslow | Other Org | `t@example.com` | something else | 2026-10-01 | 60 | no |  | thread `1a00000000000000` |\n" +
	"| J Sorensen | Desert Tech Council awards | `j@example.com` | His answers about the app | 2026-11-19 | 15 | no |  | thread `1a0000000000a003` |\n"

func TestParseThreads(t *testing.T) {
	got := ParseThreads(ledgerFixture)
	tw := got["thea-winslow"]
	if tw.Org != "Copper Kettle (financial advisory)" || tw.DraftID != "r-1000000000000000006" || tw.Thread != "1a0000000000a001" {
		t.Errorf("Thea = %+v (the I owe row must win)", tw)
	}
	if ta := got["tessa-aldridge"]; ta.DraftID != "" || ta.Thread != "1a0000000000a002" {
		t.Errorf("Tessa = %+v, want a thread and no draft id", ta)
	}
	if lo := got["lowell"]; lo.Thread != "" || lo.Ask != "Reply about his videos" {
		t.Errorf("Lowell = %+v", lo)
	}
	if js := got["j-sorensen"]; js.Thread != "1a0000000000a003" {
		t.Errorf("a person only in They owe me still counts: %+v", js)
	}
}

func TestGmailLink(t *testing.T) {
	got := GmailLink(ThreadInfo{Thread: "1a0000000000a001", DraftID: "r-1000000000000000006"})
	want := "https://mail.google.com/mail/?authuser=merl@bennusystems.com#all?compose=thread-f:1873497444986167297%2Bmsg-a:r-1000000000000000006"
	if got != want {
		t.Errorf("draft link\n got %s\nwant %s", got, want)
	}
	if got := GmailLink(ThreadInfo{Thread: "1a0000000000a002"}); got != "https://mail.google.com/mail/?authuser=merl@bennusystems.com#all/1a0000000000a002" {
		t.Errorf("thread link = %s", got)
	}
	for _, bad := range []string{"", "not-hex", "1a2b"} {
		if got := GmailLink(ThreadInfo{Thread: bad, DraftID: "r-1"}); got != "" {
			t.Errorf("GmailLink(%q) = %s, want empty", bad, got)
		}
	}
}

func TestListShowsTheReasonAndTheDraftButton(t *testing.T) {
	f := newFixture(t)
	f.files.files[pathThreads] = ledgerFixture
	f.tickAt(8, 31)

	// The morning message shows the first person with the ledger's reason.
	morning := f.out.last()
	if !strings.HasSuffix(morning.Text, "\n1 of 5: **Tessa Aldridge**, Juniper Women's Center: Schedule a tour in January") {
		t.Errorf("morning text:\n%s", morning.Text)
	}
	if len(morning.Rows) != 1 || len(morning.Rows[0]) != 3 || morning.Rows[0][2].URL == "" {
		t.Errorf("Tessa's row = %+v, want Sent, Skip, and the Gmail link", morning.Rows)
	}

	// Each tap brings the next person, with the reason and the right row.
	// Thea has a draft link; Lowell has none and keeps two buttons.
	res := f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-04", "m1")
	if !strings.Contains(res.Note, "\nNext, 2 of 5: **Thea Winslow**, Copper Kettle (financial advisory): She wants a \"Tales With Thea\" recording") {
		t.Errorf("note after Tessa:\n%s", res.Note)
	}
	if thea := res.Rows[0]; len(res.Rows) != 1 || len(thea) != 3 || thea[2].URL == "" || thea[2].ID != "" {
		t.Errorf("Thea's row = %+v", res.Rows)
	}
	f.svc.HandleButton(context.Background(), "chase:sent:1:2026-12-04", "m1")
	res = f.svc.HandleButton(context.Background(), "chase:sent:2:2026-12-04", "m1")
	if !strings.Contains(res.Note, "\nNext, 4 of 5: **Lowell**, Lantern Laboratories: Reply about his videos") {
		t.Errorf("note after Marisol:\n%s", res.Note)
	}
	if len(res.Rows) != 1 || len(res.Rows[0]) != 2 {
		t.Errorf("Lowell's row = %+v", res.Rows)
	}
	f.svc.HandleButton(context.Background(), "chase:sent:3:2026-12-04", "m1")

	// The chase names the one person left, by full name, with the reason.
	f.tickAt(12, 30)
	chase := f.out.last()
	if !strings.HasSuffix(chase.Text, "\nNext: **J Sorensen**, Desert Tech Council awards: His answers about the app") {
		t.Errorf("chase text:\n%s", chase.Text)
	}
	if len(chase.Rows) != 1 || chase.Rows[0][0].ID != "chase:sent:4:2026-12-04" {
		t.Errorf("chase rows = %+v", chase.Rows)
	}
}

func TestRealLedgerParses(t *testing.T) {
	path := os.Getenv("THREADS_MD")
	if path == "" {
		t.Skip()
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := ParseThreads(string(b))
	for _, name := range []string{"Tessa Aldridge", "Thea Winslow", "Marisol Vega Thorne", "Lowell", "J Sorensen"} {
		info := got[Slug(name)]
		t.Logf("%s | org=%q | draft=%q | link=%q | ask=%.70q", name, info.Org, info.DraftID, GmailLink(info), info.Ask)
	}
	_ = context.Background
}

func TestAnAlreadyLoadedListGetsEnrichedOnce(t *testing.T) {
	f := newFixture(t)
	f.tickAt(8, 31) // no ledger yet: the list has names only
	if st := f.state(t); st.Enriched || st.Chase[1].Org != "" {
		t.Fatalf("enriched without a ledger: %+v", st.Chase[1])
	}
	f.files.files[pathThreads] = ledgerFixture
	f.tickAt(8, 32)
	st := f.state(t)
	if !st.Enriched || st.Chase[1].Org != "Copper Kettle (financial advisory)" || st.Chase[1].Link == "" {
		t.Errorf("Thea after the ledger arrived = %+v", st.Chase[1])
	}
	puts := f.files.puts
	f.files.files[pathThreads] = "" // a later read would wipe nothing; it must not happen at all
	f.tickAt(8, 40)
	if st := f.state(t); st.Chase[1].Org == "" || f.files.puts != puts {
		t.Errorf("the list was enriched again")
	}
}
