package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// toolCall is one tool the scripted model asks for.
type toolCall struct {
	name  string
	input any
	// meanwhile runs after the previous tool call finished and before this
	// one starts. It is where another writer changes a file while the model
	// is still thinking.
	meanwhile func()
}

// toolResult is what the agent told the model about one tool call.
type toolResult struct {
	text  string
	isErr bool
}

// scriptedModel is a fake Anthropic API. On each request of a run it asks for
// the next tool call of the script, and after the last one it ends the turn.
// It records the tool result the agent sends back for each call, so a test
// sees exactly what the model would see. It answers a streaming request with
// server-sent events and a plain request with JSON.
type scriptedModel struct {
	t       *testing.T
	calls   []toolCall
	served  int
	results []toolResult
}

// newScriptedAgent returns a real Agent over store whose model is scripted.
func newScriptedAgent(t *testing.T, store *fakeStore) (*Agent, *scriptedModel) {
	t.Helper()
	m := &scriptedModel{t: t}
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return newTestAgent(srv.URL, store), m
}

func (m *scriptedModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Stream   bool `json:"stream"`
		Messages []struct {
			Content []struct {
				Type    string `json:"type"`
				IsError bool   `json:"is_error"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		m.t.Errorf("scripted model: bad request body: %v", err)
		http.Error(w, "{}", http.StatusBadRequest)
		return
	}
	// Every request after the first carries the result of the last tool call.
	if m.served > 0 && len(req.Messages) > 0 {
		for _, block := range req.Messages[len(req.Messages)-1].Content {
			if block.Type != "tool_result" {
				continue
			}
			var text []string
			for _, c := range block.Content {
				text = append(text, c.Text)
			}
			m.results = append(m.results, toolResult{text: strings.Join(text, "\n"), isErr: block.IsError})
		}
	}

	var content map[string]any
	stop := "end_turn"
	if m.served < len(m.calls) {
		call := m.calls[m.served]
		if call.meanwhile != nil {
			call.meanwhile()
		}
		content = map[string]any{"type": "tool_use", "id": fmt.Sprintf("toolu_%d", m.served), "name": call.name, "input": call.input}
		stop = "tool_use"
		m.served++
	} else {
		content = map[string]any{"type": "text", "text": "Done."}
	}

	if !req.Stream {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-haiku-5-5",
			"stop_reason": stop, "content": []any{content},
			"usage": map[string]int{"input_tokens": 1, "output_tokens": 1},
		})
		return
	}

	// The streamed form: the block starts empty and its body arrives as one delta.
	start, delta := map[string]any{"type": "text", "text": ""}, map[string]any{"type": "text_delta", "text": "Done."}
	if stop == "tool_use" {
		input, _ := json.Marshal(content["input"])
		start = map[string]any{"type": "tool_use", "id": content["id"], "name": content["name"], "input": map[string]any{}}
		delta = map[string]any{"type": "input_json_delta", "partial_json": string(input)}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	for _, ev := range []map[string]any{
		{"type": "message_start", "message": map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-haiku-5-5",
			"content": []any{}, "stop_reason": nil, "usage": map[string]int{"input_tokens": 1, "output_tokens": 0},
		}},
		{"type": "content_block_start", "index": 0, "content_block": start},
		{"type": "content_block_delta", "index": 0, "delta": delta},
		{"type": "content_block_stop", "index": 0},
		{"type": "message_delta", "delta": map[string]any{"stop_reason": stop}, "usage": map[string]int{"output_tokens": 1}},
		{"type": "message_stop"},
	} {
		b, _ := json.Marshal(ev)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev["type"], b)
	}
	w.(http.Flusher).Flush()
}

func (m *scriptedModel) script(calls []toolCall) {
	m.calls, m.served, m.results = calls, 0, nil
}

func (m *scriptedModel) answered() []toolResult {
	m.t.Helper()
	if len(m.results) != len(m.calls) {
		m.t.Fatalf("the run answered %d of %d tool calls: %+v", len(m.results), len(m.calls), m.results)
	}
	return m.results
}

// run plays one Agent.Run in which the model makes the given tool calls in
// order. It returns what the model was told about each call, and the files
// the run reports as written.
func (m *scriptedModel) run(ag *Agent, calls ...toolCall) ([]toolResult, []Written) {
	m.t.Helper()
	m.script(calls)
	_, written, err := ag.Run(context.Background(), nil, "go")
	if err != nil {
		m.t.Fatal(err)
	}
	return m.answered(), written
}

// stream is run through Agent.Stream. It also returns the events the phone
// would receive.
func (m *scriptedModel) stream(ag *Agent, calls ...toolCall) ([]toolResult, []Written, []Event) {
	m.t.Helper()
	m.script(calls)
	var events []Event
	_, written, err := ag.Stream(context.Background(), nil, "go", func(e Event) { events = append(events, e) })
	if err != nil {
		m.t.Fatal(err)
	}
	return m.answered(), written, events
}

// runTools plays the tool calls of one agent run against store.
func runTools(t *testing.T, store *fakeStore, calls ...toolCall) ([]toolResult, []Written) {
	t.Helper()
	ag, model := newScriptedAgent(t, store)
	return model.run(ag, calls...)
}

// runTool runs one tool call the way the model reaches it: through Agent.Run.
// out and isErr are the tool result the model receives.
func runTool(t *testing.T, store *fakeStore, name string, input any) (out string, isErr bool, written []Written) {
	t.Helper()
	results, written := runTools(t, store, toolCall{name: name, input: input})
	return results[0].text, results[0].isErr, written
}

const tasksDoc = "# Tasks\n\n## Business\n\n- [ ] Apply for the Verizon grant\n- [ ] Leg day Friday\n\n## Personal\n\n- [ ] Call Mom\n"

func TestEditFileReplacesOneUniqueAnchor(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	out, isErr, written := runTool(t, store, "edit_file", map[string]string{
		"path": "tasks.md", "old_text": "- [ ] Leg day Friday", "new_text": "- [ ] Leg day Saturday", "message": "move leg day",
	})
	if isErr {
		t.Fatalf("edit failed: %s", out)
	}
	want := strings.Replace(tasksDoc, "Leg day Friday", "Leg day Saturday", 1)
	if store.files["tasks.md"] != want {
		t.Errorf("file:\n%s", store.files["tasks.md"])
	}
	// The written event carries the whole new file, so the phone repaints.
	if len(written) != 1 || written[0].Path != "tasks.md" || written[0].Content != want {
		t.Errorf("written = %+v", written)
	}
}

func TestEditFileRefusesAnUnclearEdit(t *testing.T) {
	doc := "- [ ] one\n- [ ] two\n- [ ] one\n"
	for name, in := range map[string]map[string]string{
		"not found":   {"path": "tasks.md", "old_text": "- [ ] three", "new_text": "x"},
		"twice":       {"path": "tasks.md", "old_text": "- [ ] one", "new_text": "x"},
		"empty":       {"path": "tasks.md", "old_text": "", "new_text": "x"},
		"not allowed": {"path": "contexts/health.md", "old_text": "one", "new_text": "x"},
		"traversal":   {"path": "pulse/../README.md", "old_text": "one", "new_text": "x"},
	} {
		store := &fakeStore{files: map[string]string{"tasks.md": doc, "contexts/health.md": "one"}}
		out, isErr, written := runTool(t, store, "edit_file", in)
		if !isErr || len(written) != 0 || len(store.puts) != 0 {
			t.Errorf("%s: out=%q isErr=%v puts=%v", name, out, isErr, store.puts)
		}
		if name == "twice" && !strings.Contains(out, "2 times") {
			t.Errorf("twice: the model should learn the count, got %q", out)
		}
	}
}

func TestSearchFindsLinesWithPathAndNumber(t *testing.T) {
	store := &fakeStore{files: map[string]string{
		"tasks.md":               tasksDoc,
		"inbox.md":               "## Unprocessed\n\n- [ ] Ask Jesse about the 18th\n",
		"pulse/daily-brief.md":   "## Today\n\n1. **Jesse Huston** — owes a reply\n",
		"pulse/nested/deep.md":   "Jesse in a subfolder\n",
		"people/jesse-huston.md": "# Jesse Huston\n\n## Log\n- 2026-12-01 promised Jesse the deck\n",
		"README.md":              "Jesse is not in the default set\n",
	}}
	out, isErr, _ := runTool(t, store, "search", map[string]string{"query": "JESSE"})
	if isErr {
		t.Fatal(out)
	}
	for _, want := range []string{"inbox.md:3: - [ ] Ask Jesse about the 18th", "pulse/daily-brief.md:3: 1. **Jesse Huston** — owes a reply"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "README.md") || strings.Contains(out, "deep.md") || strings.Contains(out, "people/") {
		t.Errorf("the default search reached past tasks, inbox, and pulse:\n%s", out)
	}

	// A directory searches its own files; a file path searches that file.
	out, _, _ = runTool(t, store, "search", map[string]string{"query": "promised", "path": "people"})
	if !strings.Contains(out, "people/jesse-huston.md:4: - 2026-12-01 promised Jesse the deck") {
		t.Errorf("people search:\n%s", out)
	}
	out, _, _ = runTool(t, store, "search", map[string]string{"query": "verizon", "path": "tasks.md"})
	if !strings.Contains(out, "tasks.md:5: - [ ] Apply for the Verizon grant") {
		t.Errorf("file search:\n%s", out)
	}
	out, isErr, _ = runTool(t, store, "search", map[string]string{"query": "nothing like this"})
	if isErr || !strings.Contains(out, "No matches") {
		t.Errorf("no-match answer = %q, %v", out, isErr)
	}
	for _, in := range []map[string]string{{"query": ""}, {"query": "x", "path": "../secrets"}, {"query": "x", "path": "/etc"}} {
		if _, isErr, _ := runTool(t, store, "search", in); !isErr {
			t.Errorf("search %v should be refused", in)
		}
	}
}

func TestSearchIsCapped(t *testing.T) {
	var big strings.Builder
	for i := range 80 {
		fmt.Fprintf(&big, "- [ ] task %d\n", i)
	}
	files := map[string]string{"tasks.md": big.String()}
	for i := range 30 {
		files[fmt.Sprintf("pulse/f%02d.md", i)] = "task\n"
	}
	out, _, _ := runTool(t, &fakeStore{files: files}, "search", map[string]string{"query": "task"})
	if n := strings.Count(out, "\ntasks.md:") + strings.Count(out, "\npulse/"); n > searchMaxLines {
		t.Errorf("%d result lines, want at most %d", n, searchMaxLines)
	}
	if !strings.Contains(out, "Stopped at 50 matching lines") {
		t.Errorf("the cap is not reported:\n%s", out[len(out)-300:])
	}
	if !strings.Contains(out, "not searched") {
		t.Errorf("skipped files are not reported:\n%s", out[len(out)-300:])
	}
}

func TestToolDescriptionsSteerEditsAwayFromWriteFile(t *testing.T) {
	desc := map[string]string{}
	for _, tool := range toolDefs() {
		desc[tool.OfTool.Name] = tool.OfTool.Description.Value
	}
	for _, name := range []string{"list_dir", "read_file", "write_file", "edit_file", "search"} {
		if desc[name] == "" {
			t.Errorf("tool %s is missing", name)
		}
	}
	if !strings.Contains(desc["write_file"], "new file") {
		t.Errorf("write_file description = %q", desc["write_file"])
	}
	if !strings.Contains((&Agent{}).systemPrompt(), "edit_file") {
		t.Errorf("the system prompt does not prefer edit_file")
	}
}

func TestStreamEditFileEmitsTheWholeFile(t *testing.T) {
	editTurn := []string{
		`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5","content":[],"stop_reason":null,"usage":{"input_tokens":10,"output_tokens":0}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"edit_file","input":{}}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"tasks.md\",\"old_text\":\"Leg day Friday\",\"new_text\":\"Leg day Saturday\",\"message\":\"move leg day\"}"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":20}}`,
		`{"type":"message_stop"}`,
	}
	srv := sseAnthropic(t, [][]string{editTurn, sseFinalTurn()})
	defer srv.Close()
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}

	var steps []string
	var written []Event
	_, _, err := newTestAgent(srv.URL, store).Stream(context.Background(), nil, "push leg day to Saturday", func(e Event) {
		switch e.Type {
		case EventStep:
			steps = append(steps, e.Text)
		case EventWritten:
			written = append(written, e)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 1 || steps[0] != "editing tasks.md" {
		t.Errorf("steps = %v", steps)
	}
	if len(written) != 1 || written[0].Content != store.files["tasks.md"] || !strings.Contains(written[0].Content, "Leg day Saturday") {
		t.Errorf("written = %+v", written)
	}
}
