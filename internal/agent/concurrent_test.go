package agent

import (
	"fmt"
	"strings"
	"testing"
)

// These tests pin what the write tools do when another writer (the phone app,
// a scheduled job) changes a file the agent is working on. The rule: a write
// names the version of the file it was derived from, and the store refuses it
// when the file has moved on. Nothing another writer saved is ever replaced
// by content that was computed from an older read.

// says reports whether a tool result mentions every word, ignoring case.
func says(text string, words ...string) bool {
	text = strings.ToLower(text)
	for _, w := range words {
		if !strings.Contains(text, strings.ToLower(w)) {
			return false
		}
	}
	return true
}

var moveLegDay = map[string]string{
	"path": "tasks.md", "old_text": "- [ ] Leg day Friday", "new_text": "- [ ] Leg day Saturday", "message": "move leg day",
}

// ---------- edit_file ----------

func TestEditFileKeepsAChangeAnotherWriterMadeBetweenItsReadAndItsWrite(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	// The phone app checks off "Call Mom" after edit_file read the file and
	// before its write lands.
	phone := strings.Replace(tasksDoc, "- [ ] Call Mom", "- [x] Call Mom", 1)
	raced := false
	store.beforeWrite = func(path string) {
		if path == "tasks.md" && !raced {
			raced = true
			store.files["tasks.md"] = phone
		}
	}

	out, isErr, written := runTool(t, store, "edit_file", moveLegDay)

	if !raced {
		t.Fatal("the test did not stage the other writer")
	}
	if isErr {
		t.Fatalf("edit failed: %s", out)
	}
	want := strings.Replace(phone, "Leg day Friday", "Leg day Saturday", 1)
	if got := store.files["tasks.md"]; got != want {
		t.Errorf("the file must hold the phone's change and the edit, got:\n%s", got)
	}
	// The written event carries the file as it is now, so the phone repaints
	// with both changes.
	if len(written) != 1 || written[0].Path != "tasks.md" || written[0].Content != want {
		t.Errorf("written = %+v", written)
	}
}

func TestEditFileLandsAfterThreeOtherWritesInARow(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	// The phone saves three times in a row, each time right before a write
	// of the agent lands. The agent's fourth try finds the file at rest.
	theirWrites := 0
	store.beforeWrite = func(path string) {
		if path == "tasks.md" && theirWrites < 3 {
			theirWrites++
			store.files["tasks.md"] += fmt.Sprintf("- [ ] from the phone %d\n", theirWrites)
		}
	}

	out, isErr, written := runTool(t, store, "edit_file", moveLegDay)

	if theirWrites != 3 {
		t.Fatalf("the other writer got in %d time(s), want 3: the edit stopped trying too early (%q)", theirWrites, out)
	}
	if isErr {
		t.Fatalf("edit failed: %s", out)
	}
	want := strings.Replace(tasksDoc, "Leg day Friday", "Leg day Saturday", 1) +
		"- [ ] from the phone 1\n- [ ] from the phone 2\n- [ ] from the phone 3\n"
	if got := store.files["tasks.md"]; got != want {
		t.Errorf("the file must hold the phone's three lines and the edit, got:\n%s", got)
	}
	if len(written) != 1 || written[0].Content != want {
		t.Errorf("written = %+v", written)
	}
}

func TestEditFileAppliesOnTopOfAChangeMadeAfterTheModelReadTheFile(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	phone := strings.Replace(tasksDoc, "- [ ] Call Mom", "- [x] Call Mom", 1)

	results, written := runTools(t, store,
		toolCall{name: "read_file", input: map[string]string{"path": "tasks.md"}},
		toolCall{name: "edit_file", input: moveLegDay,
			// The phone app saves while the model is still thinking.
			meanwhile: func() { store.files["tasks.md"] = phone }},
	)

	if results[1].isErr {
		t.Fatalf("edit failed: %s", results[1].text)
	}
	want := strings.Replace(phone, "Leg day Friday", "Leg day Saturday", 1)
	if got := store.files["tasks.md"]; got != want {
		t.Errorf("the file must hold the phone's change and the edit, got:\n%s", got)
	}
	if len(written) != 1 || written[0].Content != want {
		t.Errorf("written = %+v", written)
	}
}

func TestEditFileReportsNotFoundWhenAnotherWriterRemovedItsAnchor(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	// Another writer rewrites the very line the edit targets.
	theirs := strings.Replace(tasksDoc, "- [ ] Leg day Friday", "- [ ] Leg day Sunday", 1)
	raced := false
	store.beforeWrite = func(path string) {
		if path == "tasks.md" && !raced {
			raced = true
			store.files["tasks.md"] = theirs
		}
	}

	out, isErr, written := runTool(t, store, "edit_file", moveLegDay)

	if !raced {
		t.Fatal("the test did not stage the other writer")
	}
	// The same words the tool uses when old_text never matched.
	want := "old_text was not found in tasks.md. Read the file and copy the text exactly, including spaces and line breaks."
	if !isErr || out != want {
		t.Errorf("isErr = %v, result = %q\nwant an error: %q", isErr, out, want)
	}
	if got := store.files["tasks.md"]; got != theirs {
		t.Errorf("the other writer's file was changed:\n%s", got)
	}
	if len(store.puts) != 0 || len(written) != 0 {
		t.Errorf("the edit wrote something: puts = %+v, written = %+v", store.puts, written)
	}
}

func TestEditFileReportsTheCountWhenAnotherWriterDuplicatedItsAnchor(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	// Another writer adds a second line with the same text.
	theirs := tasksDoc + "\n## Later\n\n- [ ] Leg day Friday\n"
	raced := false
	store.beforeWrite = func(path string) {
		if path == "tasks.md" && !raced {
			raced = true
			store.files["tasks.md"] = theirs
		}
	}

	out, isErr, written := runTool(t, store, "edit_file", moveLegDay)

	if !raced {
		t.Fatal("the test did not stage the other writer")
	}
	// The same words the tool uses when old_text matched more than once.
	want := "old_text occurs 2 times in tasks.md. Add more of the surrounding lines so it matches exactly once."
	if !isErr || out != want {
		t.Errorf("isErr = %v, result = %q\nwant an error: %q", isErr, out, want)
	}
	if got := store.files["tasks.md"]; got != theirs {
		t.Errorf("the other writer's file was changed:\n%s", got)
	}
	if len(store.puts) != 0 || len(written) != 0 {
		t.Errorf("the edit wrote something: puts = %+v, written = %+v", store.puts, written)
	}
}

func TestEditFileReportsAnErrorWhenItNeverWinsTheRace(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	// A writer that commits before every one of the agent's writes.
	theirs := tasksDoc
	store.beforeWrite = func(path string) {
		theirs += "- [ ] one more from the phone\n"
		store.files[path] = theirs
	}

	out, isErr, written := runTool(t, store, "edit_file", moveLegDay)

	if !isErr {
		t.Errorf("an edit that never landed was reported as done: %q", out)
	}
	if got := store.files["tasks.md"]; got != theirs {
		t.Errorf("the other writer's file was changed:\n%s", got)
	}
	if len(store.puts) != 0 || len(written) != 0 {
		t.Errorf("the edit wrote something: puts = %+v, written = %+v", store.puts, written)
	}
}

func TestEditFileOnAMissingFileReportsAnErrorAndCreatesNothing(t *testing.T) {
	store := &fakeStore{files: map[string]string{}}

	out, isErr, written := runTool(t, store, "edit_file", map[string]string{
		"path": "pulse/plan.md", "old_text": "draft one", "new_text": "draft two", "message": "revise plan",
	})

	if !isErr {
		t.Errorf("an edit of a file that does not exist was reported as done: %q", out)
	}
	if !says(out, "pulse/plan.md") {
		t.Errorf("the result must name the file, got %q", out)
	}
	if content, exists := store.files["pulse/plan.md"]; exists {
		t.Errorf("the edit created the file: %q", content)
	}
	if len(store.puts) != 0 || len(written) != 0 {
		t.Errorf("the edit wrote something: puts = %+v, written = %+v", store.puts, written)
	}
}

// ---------- write_file ----------

func TestWriteFileReplacesAFileThatIsStillAsItWasRead(t *testing.T) {
	store := &fakeStore{files: map[string]string{"pulse/today-workout.md": "lower body day\n"}}

	results, written := runTools(t, store,
		toolCall{name: "read_file", input: map[string]string{"path": "pulse/today-workout.md"}},
		toolCall{name: "write_file", input: map[string]string{"path": "pulse/today-workout.md", "content": "upper body day\n", "message": "swap workout"}},
	)

	if results[1].isErr {
		t.Fatalf("write failed: %s", results[1].text)
	}
	if got := store.files["pulse/today-workout.md"]; got != "upper body day\n" {
		t.Errorf("file = %q", got)
	}
	if len(written) != 1 || written[0] != (Written{Path: "pulse/today-workout.md", Content: "upper body day\n"}) {
		t.Errorf("written = %+v", written)
	}
}

func TestWriteFileRefusesWhenTheFileChangedSinceItWasRead(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	phone := tasksDoc + "- [ ] Buy eggs\n"

	results, written := runTools(t, store,
		toolCall{name: "read_file", input: map[string]string{"path": "tasks.md"}},
		toolCall{name: "write_file", input: map[string]string{"path": "tasks.md", "content": tasksDoc + "- [ ] Book the dentist\n", "message": "add dentist"},
			// The phone app adds a task while the model composes the whole
			// file from what it read earlier.
			meanwhile: func() { store.files["tasks.md"] = phone }},
	)

	write := results[1]
	if !write.isErr {
		t.Fatalf("a write computed from an old read went through: %q", write.text)
	}
	if !says(write.text, "tasks.md", "changed", "read") {
		t.Errorf("the result must tell the model the file changed since it was read and to read it again, got %q", write.text)
	}
	if got := store.files["tasks.md"]; got != phone {
		t.Errorf("the phone's task was lost:\n%s", got)
	}
	if len(store.puts) != 0 || len(written) != 0 {
		t.Errorf("the refused write still wrote: puts = %+v, written = %+v", store.puts, written)
	}
}

func TestWriteFileSucceedsOnceTheModelReadsTheFileAgain(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	phone := tasksDoc + "- [ ] Buy eggs\n"
	merged := phone + "- [ ] Book the dentist\n"
	read := toolCall{name: "read_file", input: map[string]string{"path": "tasks.md"}}

	results, written := runTools(t, store,
		read,
		toolCall{name: "write_file", input: map[string]string{"path": "tasks.md", "content": tasksDoc + "- [ ] Book the dentist\n", "message": "add dentist"},
			meanwhile: func() { store.files["tasks.md"] = phone }},
		read,
		toolCall{name: "write_file", input: map[string]string{"path": "tasks.md", "content": merged, "message": "add dentist"}},
	)

	if !results[1].isErr {
		t.Fatalf("the first write should be refused, got %q", results[1].text)
	}
	if results[2].text != phone {
		t.Fatalf("the second read = %q, want the phone's version", results[2].text)
	}
	if results[3].isErr {
		t.Fatalf("the write after a fresh read failed: %s", results[3].text)
	}
	if got := store.files["tasks.md"]; got != merged {
		t.Errorf("file:\n%s", got)
	}
	if len(written) != 1 || written[0].Content != merged {
		t.Errorf("written = %+v, want only the write that landed", written)
	}
}

func TestWriteFileWithoutAReadCreatesAFileThatDoesNotExist(t *testing.T) {
	store := &fakeStore{files: map[string]string{}}

	out, isErr, written := runTool(t, store, "write_file", map[string]string{
		"path": "drafts/post.md", "content": "first draft\n", "message": "new draft",
	})

	if isErr {
		t.Fatalf("create failed: %s", out)
	}
	if got := store.files["drafts/post.md"]; got != "first draft\n" {
		t.Errorf("file = %q", got)
	}
	if len(written) != 1 || written[0] != (Written{Path: "drafts/post.md", Content: "first draft\n"}) {
		t.Errorf("written = %+v", written)
	}
}

func TestWriteFileWithoutAReadRefusesAFileThatExists(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}

	out, isErr, written := runTool(t, store, "write_file", map[string]string{
		"path": "tasks.md", "content": "# Tasks\n\n- [ ] Only this\n", "message": "rewrite tasks",
	})

	if !isErr {
		t.Fatalf("write_file replaced a file the model never read: %q", out)
	}
	if !says(out, "tasks.md", "read") {
		t.Errorf("the result must tell the model to read the file first, got %q", out)
	}
	if got := store.files["tasks.md"]; got != tasksDoc {
		t.Errorf("the file was changed:\n%s", got)
	}
	if len(store.puts) != 0 || len(written) != 0 {
		t.Errorf("the refused write still wrote: puts = %+v, written = %+v", store.puts, written)
	}
}

func TestReadFileStillReportsAMissingFile(t *testing.T) {
	store := &fakeStore{files: map[string]string{}}

	out, isErr, _ := runTool(t, store, "read_file", map[string]string{"path": "pulse/nope.md"})

	if !isErr || !says(out, "not found") {
		t.Errorf("isErr = %v, result = %q, want a not found error", isErr, out)
	}
}

func TestWriteFileCreatesAFileThatReadFileReportedMissing(t *testing.T) {
	store := &fakeStore{files: map[string]string{}}

	results, _ := runTools(t, store,
		toolCall{name: "read_file", input: map[string]string{"path": "pulse/plan.md"}},
		toolCall{name: "write_file", input: map[string]string{"path": "pulse/plan.md", "content": "the plan\n", "message": "new plan"}},
	)

	if results[1].isErr {
		t.Fatalf("create failed: %s", results[1].text)
	}
	if got := store.files["pulse/plan.md"]; got != "the plan\n" {
		t.Errorf("file = %q", got)
	}
}

func TestWriteFileCanWriteAgainAfterItsOwnWrite(t *testing.T) {
	store := &fakeStore{files: map[string]string{}}

	results, written := runTools(t, store,
		toolCall{name: "write_file", input: map[string]string{"path": "pulse/plan.md", "content": "draft one\n", "message": "new plan"}},
		toolCall{name: "write_file", input: map[string]string{"path": "pulse/plan.md", "content": "draft two\n", "message": "revise plan"}},
	)

	if results[0].isErr || results[1].isErr {
		t.Fatalf("results = %+v, want both writes to land with no read in between", results)
	}
	if got := store.files["pulse/plan.md"]; got != "draft two\n" {
		t.Errorf("file = %q", got)
	}
	if len(written) != 2 || written[1].Content != "draft two\n" {
		t.Errorf("written = %+v", written)
	}
}

// ---------- what a run knows after edit_file ----------
//
// write_file sends a whole file, so it may replace an existing file only at a
// version the run knows: one read_file showed it, one its own write_file
// produced, or one its own edit_file produced from a version it already knew.
// An edit of a file the run never read, an edit that landed on a change the
// run never saw, and a failed edit all leave what the run knows as it was.

func TestWriteFileCanReplaceAFileTheRunReadAndThenEdited(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	rewritten := "# Tasks\n\n- [ ] Leg day Saturday\n"

	results, written := runTools(t, store,
		toolCall{name: "read_file", input: map[string]string{"path": "tasks.md"}},
		toolCall{name: "edit_file", input: moveLegDay},
		toolCall{name: "write_file", input: map[string]string{"path": "tasks.md", "content": rewritten, "message": "trim tasks"}},
	)

	if results[1].isErr {
		t.Fatalf("edit failed: %s", results[1].text)
	}
	if results[2].isErr {
		t.Fatalf("the run read the file and made the only change since, so the write needs no second read: %q", results[2].text)
	}
	if got := store.files["tasks.md"]; got != rewritten {
		t.Errorf("file:\n%s", got)
	}
	if len(written) != 2 || written[1].Content != rewritten {
		t.Errorf("written = %+v, want the edit and then the write", written)
	}
}

func TestWriteFileIsRefusedAfterAnEditOfAFileTheRunNeverRead(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	edited := strings.Replace(tasksDoc, "Leg day Friday", "Leg day Saturday", 1)

	results, written := runTools(t, store,
		toolCall{name: "edit_file", input: moveLegDay},
		// The model has seen one line of this file, not the file.
		toolCall{name: "write_file", input: map[string]string{"path": "tasks.md", "content": "# Tasks\n\n- [ ] Leg day Saturday\n", "message": "trim tasks"}},
	)

	if results[0].isErr {
		t.Fatalf("edit failed: %s", results[0].text)
	}
	write := results[1]
	if !write.isErr {
		t.Fatalf("one small edit let write_file replace a whole file the model never read: %q", write.text)
	}
	if !says(write.text, "tasks.md", "read") {
		t.Errorf("the result must name the file and tell the model to read it, got %q", write.text)
	}
	if got := store.files["tasks.md"]; got != edited {
		t.Errorf("the file must still hold the edited content, got:\n%s", got)
	}
	if len(store.puts) != 1 || len(written) != 1 || written[0].Content != edited {
		t.Errorf("only the edit should land: puts = %+v, written = %+v", store.puts, written)
	}
}

func TestWriteFileIsRefusedAfterAnEditLandedOnAChangeTheRunNeverSaw(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	phone := strings.Replace(tasksDoc, "- [ ] Call Mom", "- [x] Call Mom", 1)
	both := strings.Replace(phone, "Leg day Friday", "Leg day Saturday", 1)

	results, written := runTools(t, store,
		toolCall{name: "read_file", input: map[string]string{"path": "tasks.md"}},
		toolCall{name: "edit_file", input: moveLegDay,
			// The phone app checks off "Call Mom" after the model read the file.
			meanwhile: func() { store.files["tasks.md"] = phone }},
		// The model composes the whole file from its read and its own edit.
		// It never saw the phone's change.
		toolCall{name: "write_file", input: map[string]string{
			"path":    "tasks.md",
			"content": strings.Replace(tasksDoc, "Leg day Friday", "Leg day Saturday", 1) + "- [ ] Book the dentist\n",
			"message": "add dentist",
		}},
	)

	if results[1].isErr {
		t.Fatalf("edit failed: %s", results[1].text)
	}
	write := results[2]
	if !write.isErr {
		t.Fatalf("the write replaced a change the model never saw: %q", write.text)
	}
	if !says(write.text, "tasks.md", "read") {
		t.Errorf("the result must name the file and tell the model to read it, got %q", write.text)
	}
	if got := store.files["tasks.md"]; got != both {
		t.Errorf("the phone's change and the edit must both still be in the file, got:\n%s", got)
	}
	if len(store.puts) != 1 || len(written) != 1 {
		t.Errorf("only the edit should land: puts = %+v, written = %+v", store.puts, written)
	}
}

// The same rule when the other writer gets in during the edit itself: the
// edit's first try is refused, and its second try lands on content the model
// never saw.
func TestWriteFileIsRefusedAfterAnEditRetriedOntoAChangeTheRunNeverSaw(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	phone := strings.Replace(tasksDoc, "- [ ] Call Mom", "- [x] Call Mom", 1)
	both := strings.Replace(phone, "Leg day Friday", "Leg day Saturday", 1)
	// The phone app checks off "Call Mom" after edit_file read the file and
	// before its write lands.
	raced := false
	store.beforeWrite = func(path string) {
		if path == "tasks.md" && !raced {
			raced = true
			store.files["tasks.md"] = phone
		}
	}

	results, written := runTools(t, store,
		toolCall{name: "read_file", input: map[string]string{"path": "tasks.md"}},
		toolCall{name: "edit_file", input: moveLegDay},
		toolCall{name: "write_file", input: map[string]string{
			"path":    "tasks.md",
			"content": strings.Replace(tasksDoc, "Leg day Friday", "Leg day Saturday", 1) + "- [ ] Book the dentist\n",
			"message": "add dentist",
		}},
	)

	if !raced {
		t.Fatal("the test did not stage the other writer")
	}
	if results[1].isErr {
		t.Fatalf("edit failed: %s", results[1].text)
	}
	write := results[2]
	if !write.isErr {
		t.Fatalf("the write replaced a change the model never saw: %q", write.text)
	}
	if !says(write.text, "tasks.md", "read") {
		t.Errorf("the result must name the file and tell the model to read it, got %q", write.text)
	}
	if got := store.files["tasks.md"]; got != both {
		t.Errorf("the phone's change and the edit must both still be in the file, got:\n%s", got)
	}
	if len(store.puts) != 1 || len(written) != 1 {
		t.Errorf("only the edit should land: puts = %+v, written = %+v", store.puts, written)
	}
}

func TestWriteFileLandsOnceTheRunReadsTheFileItsEditLandedOn(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	phone := strings.Replace(tasksDoc, "- [ ] Call Mom", "- [x] Call Mom", 1)
	both := strings.Replace(phone, "Leg day Friday", "Leg day Saturday", 1)
	final := both + "- [ ] Book the dentist\n"
	read := toolCall{name: "read_file", input: map[string]string{"path": "tasks.md"}}

	results, written := runTools(t, store,
		read,
		toolCall{name: "edit_file", input: moveLegDay,
			meanwhile: func() { store.files["tasks.md"] = phone }},
		toolCall{name: "write_file", input: map[string]string{
			"path":    "tasks.md",
			"content": strings.Replace(tasksDoc, "Leg day Friday", "Leg day Saturday", 1) + "- [ ] Book the dentist\n",
			"message": "add dentist",
		}},
		read,
		toolCall{name: "write_file", input: map[string]string{"path": "tasks.md", "content": final, "message": "add dentist"}},
	)

	if !results[2].isErr {
		t.Fatalf("the first write should be refused, got %q", results[2].text)
	}
	if results[3].text != both {
		t.Fatalf("the second read = %q, want the phone's change and the edit", results[3].text)
	}
	if results[4].isErr {
		t.Fatalf("the write after a fresh read failed: %s", results[4].text)
	}
	if got := store.files["tasks.md"]; got != final {
		t.Errorf("file:\n%s", got)
	}
	if len(written) != 2 || written[1].Content != final {
		t.Errorf("written = %+v, want the edit and then the write that landed", written)
	}
}

var editThatFindsNothing = map[string]string{
	"path": "tasks.md", "old_text": "- [ ] Leg day Sunday", "new_text": "- [ ] Leg day Monday", "message": "move leg day",
}

func TestWriteFileIsRefusedAfterAFailedEditOfAFileTheRunNeverRead(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}

	results, written := runTools(t, store,
		toolCall{name: "edit_file", input: editThatFindsNothing},
		toolCall{name: "write_file", input: map[string]string{"path": "tasks.md", "content": "# Tasks\n\n- [ ] Only this\n", "message": "rewrite tasks"}},
	)

	if !results[0].isErr {
		t.Fatalf("the edit should fail, its old_text is not in the file: %q", results[0].text)
	}
	write := results[1]
	if !write.isErr {
		t.Fatalf("a failed edit let write_file replace a file the model never read: %q", write.text)
	}
	if !says(write.text, "tasks.md", "read") {
		t.Errorf("the result must name the file and tell the model to read it, got %q", write.text)
	}
	if got := store.files["tasks.md"]; got != tasksDoc {
		t.Errorf("the file was changed:\n%s", got)
	}
	if len(store.puts) != 0 || len(written) != 0 {
		t.Errorf("nothing should be written: puts = %+v, written = %+v", store.puts, written)
	}
}

func TestWriteFileStillLandsAfterAReadAndAFailedEdit(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	rewritten := tasksDoc + "- [ ] Book the dentist\n"

	results, written := runTools(t, store,
		toolCall{name: "read_file", input: map[string]string{"path": "tasks.md"}},
		toolCall{name: "edit_file", input: editThatFindsNothing},
		toolCall{name: "write_file", input: map[string]string{"path": "tasks.md", "content": rewritten, "message": "add dentist"}},
	)

	if !results[1].isErr {
		t.Fatalf("the edit should fail, its old_text is not in the file: %q", results[1].text)
	}
	if results[2].isErr {
		t.Fatalf("a failed edit made the run forget the file it read: %q", results[2].text)
	}
	if got := store.files["tasks.md"]; got != rewritten {
		t.Errorf("file:\n%s", got)
	}
	if len(written) != 1 || written[0].Content != rewritten {
		t.Errorf("written = %+v, want only the write", written)
	}
}

func TestWriteFileAfterItsOwnWriteStillRefusesAnotherWritersChange(t *testing.T) {
	store := &fakeStore{files: map[string]string{}}
	theirs := "draft one\nplus a line from the phone\n"

	results, written := runTools(t, store,
		toolCall{name: "write_file", input: map[string]string{"path": "pulse/plan.md", "content": "draft one\n", "message": "new plan"}},
		toolCall{name: "write_file", input: map[string]string{"path": "pulse/plan.md", "content": "draft two\n", "message": "revise plan"},
			meanwhile: func() { store.files["pulse/plan.md"] = theirs }},
	)

	if results[0].isErr {
		t.Fatalf("the first write failed: %s", results[0].text)
	}
	if !results[1].isErr {
		t.Fatalf("the second write replaced another writer's change: %q", results[1].text)
	}
	if !says(results[1].text, "pulse/plan.md", "read") {
		t.Errorf("the result must tell the model to read the file again, got %q", results[1].text)
	}
	if got := store.files["pulse/plan.md"]; got != theirs {
		t.Errorf("the other writer's line was lost:\n%s", got)
	}
	if len(store.puts) != 1 || len(written) != 1 {
		t.Errorf("only the first write should land: puts = %+v, written = %+v", store.puts, written)
	}
}

func TestAReadInOneRunDoesNotCoverAWriteInTheNextRun(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	ag, model := newScriptedAgent(t, store)

	model.run(ag, toolCall{name: "read_file", input: map[string]string{"path": "tasks.md"}})
	results, written := model.run(ag, toolCall{name: "write_file", input: map[string]string{
		"path": "tasks.md", "content": "# Tasks\n\n- [ ] Only this\n", "message": "rewrite tasks",
	}})

	if !results[0].isErr {
		t.Fatalf("a read from an earlier run let this run replace the file: %q", results[0].text)
	}
	if !says(results[0].text, "tasks.md", "read") {
		t.Errorf("the result must tell the model to read the file first, got %q", results[0].text)
	}
	if got := store.files["tasks.md"]; got != tasksDoc {
		t.Errorf("the file was changed:\n%s", got)
	}
	if len(store.puts) != 0 || len(written) != 0 {
		t.Errorf("the refused write still wrote: puts = %+v, written = %+v", store.puts, written)
	}
}

func TestStreamRefusesAWriteFromAnOldReadToo(t *testing.T) {
	store := &fakeStore{files: map[string]string{"tasks.md": tasksDoc}}
	phone := tasksDoc + "- [ ] Buy eggs\n"
	ag, model := newScriptedAgent(t, store)

	results, written, events := model.stream(ag,
		toolCall{name: "read_file", input: map[string]string{"path": "tasks.md"}},
		toolCall{name: "write_file", input: map[string]string{"path": "tasks.md", "content": tasksDoc + "- [ ] Book the dentist\n", "message": "add dentist"},
			meanwhile: func() { store.files["tasks.md"] = phone }},
	)

	if !results[1].isErr {
		t.Fatalf("a write computed from an old read went through: %q", results[1].text)
	}
	if got := store.files["tasks.md"]; got != phone {
		t.Errorf("the phone's task was lost:\n%s", got)
	}
	for _, e := range events {
		if e.Type == EventWritten {
			t.Errorf("a refused write sent a written event: %+v", e)
		}
	}
	if len(written) != 0 {
		t.Errorf("written = %+v", written)
	}
}
