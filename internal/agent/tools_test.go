package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func runTool(t *testing.T, store *fakeStore, name string, input any) (string, bool, []Written) {
	t.Helper()
	b, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var written []Written
	out, isErr := (&Agent{Store: store}).execTool(context.Background(), name, b, &written)
	return out, isErr, written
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
