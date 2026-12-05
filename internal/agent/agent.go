// Package agent runs Merl's real-time organizer commands: a small tool-use
// loop over the Anthropic API whose tools read and write the life-organizer
// repo. The write surface is pinned by an allowlist so the agent can never
// touch anything outside the organizer files.
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
)

const maxIterations = 8

// DefaultModel is the current small Claude model. It thinks adaptively by
// default, and that thinking counts toward MaxTokens.
const DefaultModel = "claude-haiku-5-5"

// FileStore is the storage seam; lifeorg.Client is the real implementation.
type FileStore interface {
	Get(ctx context.Context, path string) (string, error)
	Put(ctx context.Context, path, content, message string) error
	List(ctx context.Context, dir string) ([]string, error)
}

type Turn struct {
	Role    string `json:"role"` // "user" or "assistant"
	Content string `json:"content"`
}

type Written struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Event is one step of a streaming run, delivered to the client while the run
// is still going so the phone shows progress instead of a spinner.
type Event struct {
	Type string `json:"type"`
	// Text is a reply delta for EventText, a human label for EventStep, and
	// the message for EventError.
	Text string `json:"text,omitempty"`
	// Path is set on EventStep and EventWritten.
	Path string `json:"path,omitempty"`
	// Content is the complete new file contents, on EventWritten only.
	Content string `json:"content,omitempty"`
}

const (
	EventText    = "text"    // a piece of the reply as the model writes it
	EventStep    = "step"    // a tool is about to run
	EventWritten = "written" // a file changed; the client can repaint from it
	EventError   = "error"
)

type Agent struct {
	Client anthropic.Client
	Store  FileStore
	Model  string
	// Now overrides the clock in tests.
	Now func() time.Time
}

// Phoenix has no DST, so a fixed offset is exact year-round.
var phoenix = time.FixedZone("America/Phoenix", -7*3600)

func (a *Agent) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *Agent) systemPrompt() string {
	today := a.now().In(phoenix).Format("Monday, January 2, 2006")
	return `You are the agent behind Merl Martin's personal organizer app. Today is ` + today + ` (Phoenix, Arizona).

Your tools read and write markdown files in Merl's life-organizer repo. The files you will use most:
- tasks.md: the task list, with sections Business, Personal, Financial. Tasks are markdown checkboxes.
- inbox.md: unprocessed captures, newest under the Unprocessed heading.
- pulse/today-workout.md: today's workout card. pulse/workout-program.md: the program. pulse/workout-ledger.md: the log of completed workouts.
- drafts/: LinkedIn post drafts and business-card captures.

Rules:
- To change an existing file, use edit_file: copy the exact text to replace from read_file or search, and send only that text and its replacement. Use write_file only to create a new file.
- Use search to find where something is (a task, a name, a promise) before reading whole files.
- Read a file before you edit it, and preserve its existing structure and formatting exactly. Make the smallest edit that does the job.
- Never delete a file, and never drop content you were not asked to change. Additive and targeted edits only.
- If the request is ambiguous, do not guess: reply with one short clarifying question instead of writing.
- Use short, specific commit messages.
- No em dashes anywhere. Use commas or periods.
- When done, confirm what changed in one or two short sentences, naming the file.`
}

func toolDefs() []anthropic.ToolUnionParam {
	str := func(desc string) map[string]any {
		return map[string]any{"type": "string", "description": desc}
	}
	tools := []anthropic.ToolParam{
		{
			Name:        "list_dir",
			Description: anthropic.String("List the files in a directory of the organizer repo. Use an empty path for the repo root. Directories end with a slash."),
			InputSchema: anthropic.ToolInputSchemaParam{Properties: map[string]any{
				"path": str("directory path, e.g. \"pulse\" or empty for the root (required)"),
			}},
		},
		{
			Name:        "read_file",
			Description: anthropic.String("Read one file from the organizer repo and return its full contents."),
			InputSchema: anthropic.ToolInputSchemaParam{Properties: map[string]any{
				"path": str("file path, e.g. \"tasks.md\" or \"pulse/today-workout.md\" (required)"),
			}},
		},
		{
			Name:        "write_file",
			Description: anthropic.String("Create a new file in the organizer repo with the given contents. Use this only for a new file; to change an existing file, use edit_file. Only tasks.md, inbox.md, and files under pulse/ or drafts/ are writable."),
			InputSchema: anthropic.ToolInputSchemaParam{Properties: map[string]any{
				"path":    str("file path to write (required)"),
				"content": str("the complete file contents (required)"),
				"message": str("short commit message describing the change (required)"),
			}},
		},
		{
			Name:        "edit_file",
			Description: anthropic.String("Change part of an existing file: replace old_text with new_text. old_text must appear exactly once in the file, copied exactly, including spaces and line breaks; add surrounding lines if it is not unique. To delete text, send an empty new_text. Only tasks.md, inbox.md, and files under pulse/ or drafts/ are writable."),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties: map[string]any{
					"path":     str("file path to edit (required)"),
					"old_text": str("the exact text to replace; it must occur exactly once (required)"),
					"new_text": str("the replacement text (required)"),
					"message":  str("short commit message describing the change (required)"),
				},
				Required: []string{"path", "old_text", "new_text"},
			},
		},
		{
			Name: "search",
			Description: anthropic.String(fmt.Sprintf("Find lines that contain a word or phrase, case-insensitive. Returns \"path:line: text\" for each match, at most %d lines. "+
				"With no path it searches tasks.md, inbox.md, and the files directly in pulse/. A directory path searches the .md files directly in it (not subfolders); a file path searches that file. "+
				"At most %d files per search; it says which files it skipped.", searchMaxLines, searchMaxFiles)),
			InputSchema: anthropic.ToolInputSchemaParam{
				Properties: map[string]any{
					"query": str("the word or phrase to find (required)"),
					"path":  str("optional: a directory such as \"people\" or a file such as \"tasks.md\""),
				},
				Required: []string{"query"},
			},
		},
	}
	out := make([]anthropic.ToolUnionParam, len(tools))
	for i := range tools {
		out[i] = anthropic.ToolUnionParam{OfTool: &tools[i]}
	}
	return out
}

var writablePrefixes = []string{"pulse/", "drafts/"}
var writableFiles = []string{"tasks.md", "inbox.md"}

// writable pins the agent's write surface to the organizer files.
func writable(p string) bool {
	clean := path.Clean(p)
	if clean != p || strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "..") {
		return false
	}
	for _, f := range writableFiles {
		if clean == f {
			return true
		}
	}
	for _, pre := range writablePrefixes {
		if strings.HasPrefix(clean, pre) && clean != strings.TrimSuffix(pre, "/") {
			return true
		}
	}
	return false
}

// safeRead rejects traversal for reads and listings. It holds reads to the
// same canonicalization as writes (writable): the path must already be clean,
// so a raw "a/../b" cannot reach the store non-canonicalized. The empty path
// is allowed because list_dir uses it for the repo root.
func safeRead(p string) bool {
	if p == "" {
		return true
	}
	clean := path.Clean(p)
	return clean == p && !strings.HasPrefix(clean, "/") && !strings.HasPrefix(clean, "..")
}

func (a *Agent) model() anthropic.Model {
	if a.Model != "" {
		return anthropic.Model(a.Model)
	}
	return anthropic.Model(DefaultModel)
}

func textMessage(role anthropic.MessageParamRole, text string) anthropic.MessageParam {
	return anthropic.MessageParam{Role: role, Content: []anthropic.ContentBlockParamUnion{anthropic.NewTextBlock(text)}}
}

func (a *Agent) params(history []Turn, message string) anthropic.MessageNewParams {
	msgs := make([]anthropic.MessageParam, 0, len(history)+1)
	for _, t := range history {
		switch t.Role {
		case "user":
			msgs = append(msgs, textMessage(anthropic.MessageParamRoleUser, t.Content))
		case "assistant":
			msgs = append(msgs, textMessage(anthropic.MessageParamRoleAssistant, t.Content))
		}
	}
	msgs = append(msgs, textMessage(anthropic.MessageParamRoleUser, message))

	return anthropic.MessageNewParams{
		Model:     a.model(),
		MaxTokens: 4096,
		System:    []anthropic.TextBlockParam{{Text: a.systemPrompt()}},
		Tools:     toolDefs(),
		Messages:  msgs,
	}
}

// fetch produces one assistant message. The two implementations are the plain
// call and the streaming call; everything else about a run is identical.
type fetch func(context.Context, anthropic.MessageNewParams) (*anthropic.Message, error)

// Run executes one command end to end and returns the reply plus every file
// the agent wrote, so the client can refresh its views without refetching.
func (a *Agent) Run(ctx context.Context, history []Turn, message string) (string, []Written, error) {
	plain := func(ctx context.Context, p anthropic.MessageNewParams) (*anthropic.Message, error) {
		return a.Client.Messages.New(ctx, p)
	}
	return a.loop(ctx, history, message, plain, func(Event) {})
}

// Stream runs one command and calls emit as the work happens: reply text
// arrives in pieces, and every tool call is announced before it runs. The
// return values match Run, so the caller still gets the final reply and the
// full set of writes when the run finishes.
func (a *Agent) Stream(ctx context.Context, history []Turn, message string, emit func(Event)) (string, []Written, error) {
	streamed := func(ctx context.Context, p anthropic.MessageNewParams) (*anthropic.Message, error) {
		stream := a.Client.Messages.NewStreaming(ctx, p)
		var acc anthropic.Message
		for stream.Next() {
			ev := stream.Current()
			if err := acc.Accumulate(ev); err != nil {
				return nil, err
			}
			// Only text deltas reach the user; tool-input deltas are partial
			// JSON and the step event already covers them.
			if ev.Type == "content_block_delta" && ev.Delta.Text != "" {
				emit(Event{Type: EventText, Text: ev.Delta.Text})
			}
		}
		if err := stream.Err(); err != nil {
			return nil, err
		}
		return &acc, nil
	}
	return a.loop(ctx, history, message, streamed, emit)
}

func (a *Agent) loop(ctx context.Context, history []Turn, message string, next fetch, emit func(Event)) (string, []Written, error) {
	params := a.params(history, message)

	var written []Written
	for i := 0; i < maxIterations; i++ {
		resp, err := next(ctx, params)
		if err != nil {
			return "", written, fmt.Errorf("anthropic: %w", err)
		}
		params.Messages = append(params.Messages, resp.ToParam())

		if resp.StopReason != anthropic.StopReasonToolUse {
			return textOf(resp), written, nil
		}

		var results []anthropic.ContentBlockParamUnion
		for _, block := range resp.Content {
			if variant, ok := block.AsAny().(anthropic.ToolUseBlock); ok {
				input := []byte(variant.JSON.Input.Raw())
				emit(stepEvent(variant.Name, input))
				before := len(written)
				out, isErr := a.execTool(ctx, variant.Name, input, &written)
				for _, w := range written[before:] {
					emit(Event{Type: EventWritten, Path: w.Path, Content: w.Content})
				}
				results = append(results, anthropic.NewToolResultBlock(variant.ID, out, isErr))
			}
		}
		if len(results) == 0 {
			return textOf(resp), written, nil
		}
		params.Messages = append(params.Messages, anthropic.NewUserMessage(results...))
	}
	return "I hit the tool budget before finishing. The changes listed below did land; please retry the rest.", written, nil
}

var stepLabels = map[string]string{
	"list_dir":   "listing",
	"read_file":  "reading",
	"write_file": "writing",
	"edit_file":  "editing",
	"search":     "searching",
}

// stepEvent turns a pending tool call into one short line for the phone.
func stepEvent(name string, input []byte) Event {
	label := stepLabels[name]
	if label == "" {
		label = name
	}
	var in struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(input, &in); err != nil || in.Path == "" {
		return Event{Type: EventStep, Text: label}
	}
	return Event{Type: EventStep, Text: label + " " + in.Path, Path: in.Path}
}

func (a *Agent) execTool(ctx context.Context, name string, input []byte, written *[]Written) (string, bool) {
	switch name {
	case "list_dir":
		var in struct{ Path string }
		if err := json.Unmarshal(input, &in); err != nil {
			return "bad input: " + err.Error(), true
		}
		if !safeRead(in.Path) {
			return "path not allowed", true
		}
		entries, err := a.Store.List(ctx, in.Path)
		if err != nil {
			return err.Error(), true
		}
		return strings.Join(entries, "\n"), false
	case "read_file":
		var in struct{ Path string }
		if err := json.Unmarshal(input, &in); err != nil {
			return "bad input: " + err.Error(), true
		}
		if in.Path == "" || !safeRead(in.Path) {
			return "path not allowed", true
		}
		content, err := a.Store.Get(ctx, in.Path)
		if err != nil {
			return err.Error(), true
		}
		return content, false
	case "write_file":
		var in struct{ Path, Content, Message string }
		if err := json.Unmarshal(input, &in); err != nil {
			return "bad input: " + err.Error(), true
		}
		if !writable(in.Path) {
			return "write not allowed: only tasks.md, inbox.md, pulse/, and drafts/ are writable", true
		}
		if in.Message == "" {
			in.Message = "organizer agent edit"
		}
		if err := a.Store.Put(ctx, in.Path, in.Content, in.Message); err != nil {
			return err.Error(), true
		}
		*written = append(*written, Written{Path: in.Path, Content: in.Content})
		return "wrote " + in.Path, false
	case "edit_file":
		var in struct {
			Path    string `json:"path"`
			OldText string `json:"old_text"`
			NewText string `json:"new_text"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(input, &in); err != nil {
			return "bad input: " + err.Error(), true
		}
		if !writable(in.Path) {
			return "write not allowed: only tasks.md, inbox.md, pulse/, and drafts/ are writable", true
		}
		if in.OldText == "" {
			return "old_text is empty. Copy the exact text to replace from read_file or search.", true
		}
		content, err := a.Store.Get(ctx, in.Path)
		if err != nil {
			return err.Error(), true
		}
		switch n := strings.Count(content, in.OldText); n {
		case 1:
		case 0:
			return "old_text was not found in " + in.Path + ". Read the file and copy the text exactly, including spaces and line breaks.", true
		default:
			return fmt.Sprintf("old_text occurs %d times in %s. Add more of the surrounding lines so it matches exactly once.", n, in.Path), true
		}
		updated := strings.Replace(content, in.OldText, in.NewText, 1)
		if in.Message == "" {
			in.Message = "organizer agent edit"
		}
		if err := a.Store.Put(ctx, in.Path, updated, in.Message); err != nil {
			return err.Error(), true
		}
		*written = append(*written, Written{Path: in.Path, Content: updated})
		return "edited " + in.Path, false
	case "search":
		var in struct {
			Query string `json:"query"`
			Path  string `json:"path"`
		}
		if err := json.Unmarshal(input, &in); err != nil {
			return "bad input: " + err.Error(), true
		}
		return a.search(ctx, in.Query, in.Path)
	default:
		return "unknown tool " + name, true
	}
}

func textOf(m *anthropic.Message) string {
	var parts []string
	for _, block := range m.Content {
		if t, ok := block.AsAny().(anthropic.TextBlock); ok {
			parts = append(parts, t.Text)
		}
	}
	return strings.Join(parts, "\n")
}

const (
	// searchMaxLines caps the matching lines one search returns.
	searchMaxLines = 50
	// searchMaxFiles caps the files one search reads, since each is a
	// GitHub call. The model narrows the path when it hits this.
	searchMaxFiles = 20
	searchLineMax  = 200
)

// searchDefault is what a search with no path covers: the task list, the
// inbox, and the files directly in pulse/.
var searchDefault = []string{"tasks.md", "inbox.md"}

// search finds lines containing query, case-insensitive, and returns them as
// "path:line: text". It reads through the same pinned repo client as the
// other tools and never goes below one directory level.
func (a *Agent) search(ctx context.Context, query, dir string) (string, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return "query is empty", true
	}
	if !safeRead(dir) {
		return "path not allowed", true
	}
	files, err := a.searchFiles(ctx, dir)
	if err != nil {
		return err.Error(), true
	}
	var skipped []string
	if len(files) > searchMaxFiles {
		files, skipped = files[:searchMaxFiles], files[searchMaxFiles:]
	}

	var hits, unreadable []string
	capped := false
search:
	for _, f := range files {
		content, err := a.Store.Get(ctx, f)
		if err != nil {
			unreadable = append(unreadable, f)
			continue
		}
		for i, line := range strings.Split(content, "\n") {
			if !strings.Contains(strings.ToLower(line), q) {
				continue
			}
			if len(hits) == searchMaxLines {
				capped = true
				break search
			}
			hits = append(hits, fmt.Sprintf("%s:%d: %s", f, i+1, clipRunes(strings.TrimSpace(line), searchLineMax)))
		}
	}

	var b strings.Builder
	if len(hits) == 0 {
		fmt.Fprintf(&b, "No matches for %q in %d file(s).", query, len(files))
	} else {
		fmt.Fprintf(&b, "Matches for %q:\n%s", query, strings.Join(hits, "\n"))
	}
	if capped {
		fmt.Fprintf(&b, "\nStopped at %d matching lines. Use a longer query or a narrower path.", searchMaxLines)
	}
	if len(skipped) > 0 {
		fmt.Fprintf(&b, "\n%d file(s) not searched (limit %d): %s. Pass one as the path to search it.", len(skipped), searchMaxFiles, strings.Join(skipped, ", "))
	}
	if len(unreadable) > 0 {
		fmt.Fprintf(&b, "\nCould not read: %s.", strings.Join(unreadable, ", "))
	}
	return b.String(), false
}

// searchFiles is the file list for one search: the default set, one file,
// or the .md files directly in one directory.
func (a *Agent) searchFiles(ctx context.Context, dir string) ([]string, error) {
	switch {
	case dir == "":
		entries, err := a.Store.List(ctx, "pulse")
		if err != nil {
			return nil, err
		}
		return append(append([]string{}, searchDefault...), mdFiles(entries)...), nil
	case path.Ext(dir) != "":
		return []string{dir}, nil
	}
	entries, err := a.Store.List(ctx, dir)
	if err != nil {
		return nil, err
	}
	return mdFiles(entries), nil
}

func mdFiles(entries []string) []string {
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e, ".md") && safeRead(e) {
			out = append(out, e)
		}
	}
	return out
}

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
