// Package discordbot is the Discord side of Merl's assistant: one bot in his
// private server that posts as three voices and passes his messages and
// taps to the claudia core. It holds no assistant logic of its own.
package discordbot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"

	"personalwebsite/internal/claudia"
)

type Config struct {
	Token string
	// GuildID pins the server. Empty means the bot must be in exactly one.
	GuildID string
	// UserID is the only account the bot listens to. Empty means the
	// server's owner, which is Merl in his own private server.
	UserID string
	// CasaChannel and ScoreChannel are channel names, "casa" and "score" by
	// default.
	CasaChannel  string
	ScoreChannel string
}

const (
	webhookName  = "claudia-voices"
	tickEvery    = 30 * time.Second
	handleBudget = 60 * time.Second
	maxContent   = 2000 // Discord's limit for one message
	maxImages    = 3
	maxImageSize = 5 << 20
	// suppressNotifications keeps the #score record from buzzing the phone a
	// second time for a count #casa already delivered.
	suppressNotifications discordgo.MessageFlags = 1 << 12
	skipModalPrefix                              = "skip|"
)

// Core is what the bot needs from the assistant. claudia.Service is it.
type Core interface {
	Tick(ctx context.Context)
	HandleMessage(ctx context.Context, in claudia.In)
	HandleButton(ctx context.Context, id, messageID string) claudia.ButtonResult
	HandleSkip(ctx context.Context, id, reason string) claudia.ButtonResult
}

type Bot struct {
	// Core must be set before Run.
	Core Core

	cfg  Config
	s    *discordgo.Session
	http *http.Client

	mu       sync.Mutex
	ready    bool
	userID   string
	channels map[string]string // "casa"/"score" -> channel id
	hooks    map[string]*discordgo.Webhook
	noHooks  map[string]bool // channels where the webhook could not be made
}

func New(cfg Config) (*Bot, error) {
	if cfg.Token == "" {
		return nil, errors.New("discordbot: no token")
	}
	if cfg.CasaChannel == "" {
		cfg.CasaChannel = "casa"
	}
	if cfg.ScoreChannel == "" {
		cfg.ScoreChannel = "score"
	}
	s, err := discordgo.New("Bot " + cfg.Token)
	if err != nil {
		return nil, fmt.Errorf("discordbot: %w", err)
	}
	// Message content is a privileged intent: it must also be switched on
	// for the bot in the Discord developer portal.
	s.Identify.Intents = discordgo.IntentsGuilds | discordgo.IntentsGuildMessages | discordgo.IntentMessageContent
	b := &Bot{
		cfg:      cfg,
		s:        s,
		http:     &http.Client{Timeout: 20 * time.Second},
		channels: map[string]string{},
		hooks:    map[string]*discordgo.Webhook{},
		noHooks:  map[string]bool{},
	}
	s.AddHandler(b.onMessage)
	s.AddHandler(b.onInteraction)
	return b, nil
}

// Run connects, finds the server and its channels, and then drives the
// assistant's clock until ctx ends. It keeps retrying setup, so the service
// can be deployed before the bot is invited to the server.
func (b *Bot) Run(ctx context.Context) {
	for {
		err := b.s.Open()
		if err == nil {
			break
		}
		log.Printf("discordbot: connect: %v", err)
		if !sleep(ctx, tickEvery) {
			return
		}
	}
	defer b.s.Close()

	for {
		err := b.resolve()
		if err == nil {
			break
		}
		log.Printf("discordbot: setup: %v", err)
		if !sleep(ctx, tickEvery) {
			return
		}
	}
	log.Print("discordbot: ready")

	t := time.NewTicker(tickEvery)
	defer t.Stop()
	for {
		tctx, cancel := context.WithTimeout(ctx, handleBudget)
		b.Core.Tick(tctx)
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// resolve finds the one server, the account to listen to, and the channels.
func (b *Bot) resolve() error {
	guildID := b.cfg.GuildID
	if guildID == "" {
		guilds, err := b.s.UserGuilds(10, "", "", false)
		if err != nil {
			return fmt.Errorf("list servers: %w", err)
		}
		switch len(guilds) {
		case 0:
			return errors.New("the bot is not in a server yet; invite it to your private server")
		case 1:
			guildID = guilds[0].ID
		default:
			return fmt.Errorf("the bot is in %d servers; set DISCORD_GUILD_ID to the private one", len(guilds))
		}
	}
	userID := b.cfg.UserID
	if userID == "" {
		g, err := b.s.Guild(guildID)
		if err != nil {
			return fmt.Errorf("read server: %w", err)
		}
		userID = g.OwnerID
	}
	chans, err := b.s.GuildChannels(guildID)
	if err != nil {
		return fmt.Errorf("list channels: %w", err)
	}
	found := map[string]string{}
	for _, c := range chans {
		if c.Type != discordgo.ChannelTypeGuildText {
			continue
		}
		switch strings.ToLower(c.Name) {
		case strings.ToLower(b.cfg.CasaChannel):
			found[claudia.ChannelCasa] = c.ID
		case strings.ToLower(b.cfg.ScoreChannel):
			found[claudia.ChannelScore] = c.ID
		}
	}
	if found[claudia.ChannelCasa] == "" {
		return fmt.Errorf("no #%s text channel in the server", b.cfg.CasaChannel)
	}
	if found[claudia.ChannelScore] == "" {
		log.Printf("discordbot: no #%s channel; the score record stays in the repo only", b.cfg.ScoreChannel)
	}
	b.mu.Lock()
	b.userID, b.channels, b.ready = userID, found, true
	b.mu.Unlock()
	return nil
}

func (b *Bot) channel(name string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.channels[name]
}

func (b *Bot) listensTo(userID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ready && userID != "" && userID == b.userID
}

// hook returns the bot's own webhook for a channel, making it on first use.
// A webhook is what lets one bot post under three names. Buttons work on it
// because the bot's application owns it.
func (b *Bot) hook(channelID string) *discordgo.Webhook {
	b.mu.Lock()
	defer b.mu.Unlock()
	if h := b.hooks[channelID]; h != nil {
		return h
	}
	if b.noHooks[channelID] {
		return nil
	}
	self := ""
	if b.s.State != nil && b.s.State.User != nil {
		self = b.s.State.User.ID
	}
	if existing, err := b.s.ChannelWebhooks(channelID); err == nil {
		for _, h := range existing {
			if h.Name == webhookName && h.Token != "" && h.User != nil && h.User.ID == self {
				b.hooks[channelID] = h
				return h
			}
		}
	}
	h, err := b.s.WebhookCreate(channelID, webhookName, "")
	if err != nil {
		log.Printf("discordbot: cannot make a webhook (give the bot Manage Webhooks); posting under the bot's own name: %v", err)
		b.noHooks[channelID] = true
		return nil
	}
	b.hooks[channelID] = h
	return h
}

// Send posts one message as a voice. It implements claudia.Sender.
func (b *Bot) Send(_ context.Context, o claudia.Outgoing, soul claudia.Soul) (string, error) {
	channelID := b.channel(o.Channel)
	if channelID == "" {
		return "", nil // no such channel (the optional #score): nothing to do
	}
	var flags discordgo.MessageFlags
	if o.Channel == claudia.ChannelScore {
		flags = suppressNotifications
	}
	// Stored text can hold "@everyone" or a role mention. Nothing the bot
	// posts is allowed to ping anyone.
	noPings := &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}}

	if h := b.hook(channelID); h != nil {
		m, err := b.s.WebhookExecute(h.ID, h.Token, true, &discordgo.WebhookParams{
			Content:         clip(o.Text, maxContent),
			Username:        soul.Name,
			AvatarURL:       soul.Avatar,
			Components:      toComponents(o.Rows),
			AllowedMentions: noPings,
			Flags:           flags,
		})
		if err == nil {
			return m.ID, nil
		}
		log.Printf("discordbot: webhook send failed, posting under the bot's own name: %v", err)
		b.mu.Lock()
		delete(b.hooks, channelID)
		b.mu.Unlock()
	}
	m, err := b.s.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
		Content:         clip("**"+soul.Name+"**\n"+o.Text, maxContent),
		Components:      toComponents(o.Rows),
		AllowedMentions: noPings,
		Flags:           flags,
	})
	if err != nil {
		return "", err
	}
	return m.ID, nil
}

func (b *Bot) onMessage(_ *discordgo.Session, m *discordgo.MessageCreate) {
	if m.Author == nil || m.Author.Bot || m.WebhookID != "" {
		return
	}
	if !b.listensTo(m.Author.ID) || m.ChannelID != b.channel(claudia.ChannelCasa) {
		return
	}
	in := claudia.In{Text: m.Content}
	if m.MessageReference != nil {
		in.ReplyTo = m.MessageReference.MessageID
	}
	ctx, cancel := context.WithTimeout(context.Background(), handleBudget)
	defer cancel()
	for _, a := range m.Attachments {
		mt := imageType(a.ContentType)
		if mt == "" || a.Size > maxImageSize || len(in.Images) >= maxImages {
			in.ImagesSkipped++
			continue
		}
		data, err := b.download(ctx, a.URL)
		if err != nil {
			log.Printf("discordbot: attachment: %v", err)
			in.ImagesSkipped++
			continue
		}
		in.Images = append(in.Images, claudia.Image{MediaType: mt, Data: data})
	}
	b.Core.HandleMessage(ctx, in)
}

func (b *Bot) onInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	userID := ""
	switch {
	case i.Member != nil && i.Member.User != nil:
		userID = i.Member.User.ID
	case i.User != nil:
		userID = i.User.ID
	}
	if !b.listensTo(userID) {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{Content: "These buttons belong to someone else.", Flags: discordgo.MessageFlagsEphemeral},
		})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), handleBudget)
	defer cancel()

	var res claudia.ButtonResult
	switch i.Type {
	case discordgo.InteractionMessageComponent:
		id := i.MessageComponentData().CustomID
		messageID := ""
		if i.Message != nil {
			messageID = i.Message.ID
		}
		res = b.Core.HandleButton(ctx, id, messageID)
		if res.AskReason {
			err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseModal,
				Data: &discordgo.InteractionResponseData{
					CustomID: skipModalPrefix + id,
					Title:    "Why skip?",
					Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
						discordgo.TextInput{CustomID: "reason", Label: "Reason", Style: discordgo.TextInputShort, Required: true, MaxLength: 200},
					}}},
				},
			})
			if err != nil {
				log.Printf("discordbot: reason box: %v", err)
			}
			return
		}
	case discordgo.InteractionModalSubmit:
		data := i.ModalSubmitData()
		id, ok := strings.CutPrefix(data.CustomID, skipModalPrefix)
		if !ok {
			return
		}
		res = b.Core.HandleSkip(ctx, id, modalValue(data.Components))
	default:
		return
	}

	content := ""
	if i.Message != nil {
		content = i.Message.Content
	}
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{Content: withNote(content, res.Note), Components: toComponents(res.Rows)},
	})
	if err != nil {
		log.Printf("discordbot: tap answer: %v", err)
	}
	if res.After != nil {
		res.After(ctx)
	}
}

// modalValue reads the one text field out of a submitted reason box.
func modalValue(rows []discordgo.MessageComponent) string {
	for _, row := range rows {
		var inner []discordgo.MessageComponent
		switch r := row.(type) {
		case *discordgo.ActionsRow:
			inner = r.Components
		case discordgo.ActionsRow:
			inner = r.Components
		}
		for _, c := range inner {
			switch t := c.(type) {
			case *discordgo.TextInput:
				return t.Value
			case discordgo.TextInput:
				return t.Value
			}
		}
	}
	return ""
}

var styles = map[string]discordgo.ButtonStyle{
	"primary":   discordgo.PrimaryButton,
	"success":   discordgo.SuccessButton,
	"secondary": discordgo.SecondaryButton,
	"danger":    discordgo.DangerButton,
}

// toComponents turns button rows into Discord's shape. It always returns a
// non-nil slice: an empty one is how a message's buttons get removed.
func toComponents(rows [][]claudia.Button) []discordgo.MessageComponent {
	out := []discordgo.MessageComponent{}
	for _, row := range rows {
		if len(out) == 5 {
			break
		}
		var buttons []discordgo.MessageComponent
		for _, btn := range row {
			if len(buttons) == 5 || btn.Label == "" {
				continue
			}
			if btn.URL != "" {
				// A link button opens the page and sends the bot nothing.
				if strings.HasPrefix(btn.URL, "https://") && len(btn.URL) <= 512 {
					buttons = append(buttons, discordgo.Button{Label: clip(btn.Label, 80), Style: discordgo.LinkButton, URL: btn.URL})
				}
				continue
			}
			if btn.ID == "" {
				continue
			}
			style, ok := styles[btn.Style]
			if !ok {
				style = discordgo.SecondaryButton
			}
			buttons = append(buttons, discordgo.Button{Label: clip(btn.Label, 80), Style: style, CustomID: btn.ID})
		}
		if len(buttons) > 0 {
			out = append(out, discordgo.ActionsRow{Components: buttons})
		}
	}
	return out
}

// withNote adds the answer to a tap under the message it was tapped on, as
// quote lines, so the message keeps its own text and shows what happened. A
// note of two lines (the answer, then the next person) stays two lines.
//
// Each tap adds a note, so a message tapped five times could pass Discord's
// limit. When it would, the oldest notes go first, one line at a time: the
// message's own text and the newest note, which names the person the
// buttons are for, always stay.
func withNote(content, note string) string {
	if note == "" {
		return clip(content, maxContent)
	}
	add := "\n> " + strings.ReplaceAll(strings.TrimSpace(note), "\n", "\n> ")
	room := maxContent - len([]rune(add))
	if room < 0 {
		return clip(note, maxContent)
	}
	for len([]rune(content)) > room {
		shorter, ok := dropOldestNote(content)
		if !ok {
			break
		}
		content = shorter
	}
	return clip(content, room) + add
}

// dropOldestNote removes the first quote line from a message, which is the
// oldest note a tap left on it. ok is false when there is none.
func dropOldestNote(content string) (shorter string, ok bool) {
	lines := strings.Split(content, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "> ") {
			return strings.Join(append(lines[:i:i], lines[i+1:]...), "\n"), true
		}
	}
	return content, false
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:max(n, 0)])
	}
	return string(r[:n-1]) + "…"
}

// imageType returns the media type when an attachment is an image the model
// can read, and "" otherwise.
func imageType(contentType string) string {
	mt := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch mt {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return mt
	}
	return ""
}

// discordCDN reports whether a URL is one of Discord's own attachment hosts.
// The bot downloads nothing from anywhere else.
func discordCDN(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return false
	}
	switch u.Hostname() {
	case "cdn.discordapp.com", "media.discordapp.net":
		return true
	}
	return false
}

func (b *Bot) download(ctx context.Context, raw string) ([]byte, error) {
	if !discordCDN(raw) {
		return nil, errors.New("not a Discord attachment URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	res, err := b.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxImageSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImageSize {
		return nil, errors.New("attachment too large")
	}
	return data, nil
}
