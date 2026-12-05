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
	"| Taylor Wellman | Financial Potion (financial advisory) | `t@example.com` | She wants a \"Tales With Taylor\" recording about the app | 2026-11-04, her note | 30 | yes, unsent, created 2026-11-06 23:26, draft `r-2310580171031179190` | picked | thread `1a1a73a95a428bbe` |\n" +
	"| Tammy Abernethy | Hope Women's Center | `x@example.com` | Schedule a tour in January | 2026-12-03 | 1 | yes, created 2026-12-04, asks her to pick a date | new | thread `1a234630ab6c85e0` |\n" +
	"| Logan | Leviathan Laboratories | `l@example.com` | Reply about his videos | 2026-11-17 | 17 | no |  |  |\n" +
	"\n## They owe me\n\n" +
	"| Person | Org | Email | What they owe | Last message | Days silent | Draft exists | Next action | Source |\n" +
	"|---|---|---|---|---|---|---|---|---|\n" +
	"| Taylor Wellman | Other Org | `t@example.com` | something else | 2026-10-01 | 60 | no |  | thread `1a00000000000000` |\n" +
	"| J Solinsky | AZ Tech Council awards | `j@example.com` | His answers about the app | 2026-11-19 | 15 | no |  | thread `1a1f157e9d963936` |\n"

func TestParseThreads(t *testing.T) {
	got := ParseThreads(ledgerFixture)
	tw := got["taylor-wellman"]
	if tw.Org != "Financial Potion (financial advisory)" || tw.DraftID != "r-2310580171031179190" || tw.Thread != "1a1a73a95a428bbe" {
		t.Errorf("Taylor = %+v (the I owe row must win)", tw)
	}
	if ta := got["tammy-abernethy"]; ta.DraftID != "" || ta.Thread != "1a234630ab6c85e0" {
		t.Errorf("Tammy = %+v, want a thread and no draft id", ta)
	}
	if lo := got["logan"]; lo.Thread != "" || lo.Ask != "Reply about his videos" {
		t.Errorf("Logan = %+v", lo)
	}
	if js := got["j-solinsky"]; js.Thread != "1a1f157e9d963936" {
		t.Errorf("a person only in They owe me still counts: %+v", js)
	}
}

func TestGmailLink(t *testing.T) {
	got := GmailLink(ThreadInfo{Thread: "1a1a73a95a428bbe", DraftID: "r-2310580171031179190"})
	want := "https://mail.google.com/mail/?authuser=merl@bennusystems.com#all?compose=thread-f:1880942965581581246%2Bmsg-a:r-2310580171031179190"
	if got != want {
		t.Errorf("draft link\n got %s\nwant %s", got, want)
	}
	if got := GmailLink(ThreadInfo{Thread: "1a234630ab6c85e0"}); got != "https://mail.google.com/mail/?authuser=merl@bennusystems.com#all/1a234630ab6c85e0" {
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
	if !strings.HasSuffix(morning.Text, "\n1 of 5: **Tammy Abernethy**, Hope Women's Center: Schedule a tour in January") {
		t.Errorf("morning text:\n%s", morning.Text)
	}
	if len(morning.Rows) != 1 || len(morning.Rows[0]) != 3 || morning.Rows[0][2].URL == "" {
		t.Errorf("Tammy's row = %+v, want Sent, Skip, and the Gmail link", morning.Rows)
	}

	// Each tap brings the next person, with the reason and the right row.
	// Taylor has a draft link; Logan has none and keeps two buttons.
	res := f.svc.HandleButton(context.Background(), "chase:sent:0:2026-12-04", "m1")
	if !strings.Contains(res.Note, "\nNext, 2 of 5: **Taylor Wellman**, Financial Potion (financial advisory): She wants a \"Tales With Taylor\" recording") {
		t.Errorf("note after Tammy:\n%s", res.Note)
	}
	if taylor := res.Rows[0]; len(res.Rows) != 1 || len(taylor) != 3 || taylor[2].URL == "" || taylor[2].ID != "" {
		t.Errorf("Taylor's row = %+v", res.Rows)
	}
	f.svc.HandleButton(context.Background(), "chase:sent:1:2026-12-04", "m1")
	res = f.svc.HandleButton(context.Background(), "chase:sent:2:2026-12-04", "m1")
	if !strings.Contains(res.Note, "\nNext, 4 of 5: **Logan**, Leviathan Laboratories: Reply about his videos") {
		t.Errorf("note after Melissa:\n%s", res.Note)
	}
	if len(res.Rows) != 1 || len(res.Rows[0]) != 2 {
		t.Errorf("Logan's row = %+v", res.Rows)
	}
	f.svc.HandleButton(context.Background(), "chase:sent:3:2026-12-04", "m1")

	// The chase names the one person left, by full name, with the reason.
	f.tickAt(12, 30)
	chase := f.out.last()
	if !strings.HasSuffix(chase.Text, "\nNext: **J Solinsky**, AZ Tech Council awards: His answers about the app") {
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
	for _, name := range []string{"Tammy Abernethy", "Taylor Wellman", "Melissa Villegas Drake", "Logan", "J Solinsky"} {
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
	if !st.Enriched || st.Chase[1].Org != "Financial Potion (financial advisory)" || st.Chase[1].Link == "" {
		t.Errorf("Taylor after the ledger arrived = %+v", st.Chase[1])
	}
	puts := f.files.puts
	f.files.files[pathThreads] = "" // a later read would wipe nothing; it must not happen at all
	f.tickAt(8, 40)
	if st := f.state(t); st.Chase[1].Org == "" || f.files.puts != puts {
		t.Errorf("the list was enriched again")
	}
}
