package discordbot

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"

	"personalwebsite/internal/claudia"
)

func TestToComponents(t *testing.T) {
	// Nil rows still give a non-nil slice: that is how buttons get removed.
	if got := toComponents(nil); got == nil || len(got) != 0 {
		t.Fatalf("toComponents(nil) = %#v, want an empty non-nil slice", got)
	}

	rows := [][]claudia.Button{
		{{ID: "chase:sent:0:2026-12-04", Label: "Sent: Tammy", Style: "success"}, {ID: "chase:skip:0:2026-12-04", Label: "Skip Tammy", Style: "secondary"}},
		{{ID: "", Label: "no id"}}, // dropped, and its empty row with it
		{{ID: "x", Label: strings.Repeat("L", 200), Style: "unknown"}},
	}
	got := toComponents(rows)
	if len(got) != 2 {
		t.Fatalf("rows = %d, want 2", len(got))
	}
	first := got[0].(discordgo.ActionsRow).Components
	if len(first) != 2 {
		t.Fatalf("first row = %d buttons", len(first))
	}
	sent := first[0].(discordgo.Button)
	if sent.CustomID != "chase:sent:0:2026-12-04" || sent.Style != discordgo.SuccessButton {
		t.Errorf("sent button = %+v", sent)
	}
	long := got[1].(discordgo.ActionsRow).Components[0].(discordgo.Button)
	if n := len([]rune(long.Label)); n != 80 {
		t.Errorf("label length = %d, want Discord's limit of 80", n)
	}
	if long.Style != discordgo.SecondaryButton {
		t.Errorf("unknown style = %v, want secondary", long.Style)
	}

	// Discord allows five rows on one message.
	var many [][]claudia.Button
	for range 8 {
		many = append(many, []claudia.Button{{ID: "a", Label: "b"}})
	}
	if got := toComponents(many); len(got) != 5 {
		t.Errorf("rows = %d, want 5", len(got))
	}
}

func TestWithNote(t *testing.T) {
	if got := withNote("Five people today.", "Eso. Tammy is done."); got != "Five people today.\n> Eso. Tammy is done." {
		t.Errorf("got %q", got)
	}
	if got := withNote("Text", ""); got != "Text" {
		t.Errorf("no note: %q", got)
	}
	// A message already at the limit keeps the note and gives up its tail.
	got := withNote(strings.Repeat("x", maxContent), "Saved.")
	if n := len([]rune(got)); n > maxContent {
		t.Errorf("length = %d, over Discord's limit", n)
	}
	if !strings.HasSuffix(got, "\n> Saved.") {
		t.Errorf("the note was cut off: %q", got[len(got)-20:])
	}
}

func TestImageType(t *testing.T) {
	for in, want := range map[string]string{
		"image/png":                "image/png",
		"image/JPEG; charset=x":    "image/jpeg",
		"image/webp":               "image/webp",
		"image/svg+xml":            "",
		"application/pdf":          "",
		"":                         "",
		"video/mp4":                "",
		"text/html; charset=utf-8": "",
	} {
		if got := imageType(in); got != want {
			t.Errorf("imageType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDiscordCDN(t *testing.T) {
	for in, want := range map[string]bool{
		"https://cdn.discordapp.com/attachments/1/2/shot.png?ex=1": true,
		"https://media.discordapp.net/attachments/1/2/shot.png":    true,
		"http://cdn.discordapp.com/attachments/1/2/shot.png":       false,
		"https://cdn.discordapp.com.evil.example/shot.png":         false,
		"https://evil.example/cdn.discordapp.com/shot.png":         false,
		"https://169.254.169.254/latest/meta-data":                 false,
		"file:///etc/passwd": false,
		"":                   false,
	} {
		if got := discordCDN(in); got != want {
			t.Errorf("discordCDN(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestOnlyTheOwnerIsHeard(t *testing.T) {
	b := &Bot{channels: map[string]string{}}
	if b.listensTo("123") {
		t.Errorf("a bot that has not finished setup must listen to nobody")
	}
	b.userID, b.ready = "123", true
	if !b.listensTo("123") || b.listensTo("456") || b.listensTo("") {
		t.Errorf("listensTo is wrong for owner/other/empty")
	}
}

func TestModalValue(t *testing.T) {
	rows := []discordgo.MessageComponent{
		&discordgo.ActionsRow{Components: []discordgo.MessageComponent{&discordgo.TextInput{CustomID: "reason", Value: "he called me"}}},
	}
	if got := modalValue(rows); got != "he called me" {
		t.Errorf("modalValue = %q", got)
	}
	if got := modalValue(nil); got != "" {
		t.Errorf("empty modal = %q", got)
	}
}

func TestLinkButtons(t *testing.T) {
	rows := [][]claudia.Button{{
		{ID: "chase:sent:0:2026-12-04", Label: "Sent: Taylor", Style: "success"},
		{Label: "Open draft", URL: "https://mail.google.com/mail/?authuser=merl@bennusystems.com#all/1a1a73a95a428bbe"},
		{Label: "Bad link", URL: "javascript:alert(1)"},
	}}
	got := toComponents(rows)[0].(discordgo.ActionsRow).Components
	if len(got) != 2 {
		t.Fatalf("buttons = %d, want 2 (the non-https link is dropped)", len(got))
	}
	link := got[1].(discordgo.Button)
	if link.Style != discordgo.LinkButton || link.CustomID != "" || !strings.HasPrefix(link.URL, "https://mail.google.com/") {
		t.Errorf("link button = %+v", link)
	}
}
