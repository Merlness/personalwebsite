package lifeorg

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func newClient(upstream string) *Client {
	return &Client{Token: "tok", Owner: "Merlness", Repo: "life-organizer", Branch: "main", Upstream: upstream}
}

// The lost update this API exists to stop. A caller reads a file, another
// writer changes it, and the caller writes what it computed from its old
// read. The write names the version it was derived from, so it is refused
// and the other writer's change stays.
func TestPutVersionRefusesAWriteDerivedFromAStaleRead(t *testing.T) {
	gh := newFakeGitHub(t, map[string]string{"tasks.md": "- [ ] Call Mom\n"})
	c := newClient(gh.URL)
	ctx := context.Background()

	// The caller reads version one.
	mine, v1, err := c.GetVersion(ctx, "tasks.md")
	if err != nil {
		t.Fatal(err)
	}
	// The phone app moves the file to version two.
	theirs := "- [x] Call Mom\n- [ ] Buy eggs\n"
	gh.commit("tasks.md", theirs)

	// The caller writes its edit of version one.
	_, err = c.PutVersion(ctx, "tasks.md", mine+"- [ ] Leg day\n", v1, "add leg day")

	if !errors.Is(err, ErrConflict) {
		t.Errorf("err = %v, want ErrConflict", err)
	}
	if got := gh.file("tasks.md"); got != theirs {
		t.Errorf("the phone's change was lost, the file is now:\n%s", got)
	}
}

func TestGetDecodesContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("missing auth header")
		}
		json.NewEncoder(w).Encode(map[string]string{
			"content":  base64.StdEncoding.EncodeToString([]byte("hello café")),
			"encoding": "base64",
			"sha":      "abc",
		})
	}))
	defer srv.Close()

	got, err := newClient(srv.URL).Get(context.Background(), "tasks.md")
	if err != nil {
		t.Fatal(err)
	}
	if got != "hello café" {
		t.Fatalf("got %q", got)
	}
}

func TestGetVersionReturnsContentAndVersionFromOneRead(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		json.NewEncoder(w).Encode(map[string]string{
			"content":  base64.StdEncoding.EncodeToString([]byte("hello café")),
			"encoding": "base64",
			"sha":      "abc",
		})
	}))
	defer srv.Close()

	content, version, err := newClient(srv.URL).GetVersion(context.Background(), "tasks.md")
	if err != nil {
		t.Fatal(err)
	}
	if content != "hello café" || version != "abc" {
		t.Errorf("got content %q at version %q, want \"hello café\" at \"abc\"", content, version)
	}
	if requests != 1 {
		t.Errorf("GetVersion made %d upstream requests, want 1: content and version must come from the same read", requests)
	}
}

func TestGetVersionOnAMissingFileIsNotAnError(t *testing.T) {
	gh := newFakeGitHub(t, nil)

	content, version, err := newClient(gh.URL).GetVersion(context.Background(), "pulse/new.md")

	if err != nil || content != "" || version != "" {
		t.Errorf("got (%q, %q, %v), want empty content, empty version, and no error", content, version, err)
	}
}

func TestGetVersionSurfacesUpstreamErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"upstream exploded"}`, http.StatusInternalServerError)
	}))
	defer srv.Close()

	_, _, err := newClient(srv.URL).GetVersion(context.Background(), "tasks.md")

	if err == nil || !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "upstream exploded") {
		t.Fatalf("error should carry status and body, got %v", err)
	}
}

func TestGetOnAMissingFileStillSaysNotFound(t *testing.T) {
	gh := newFakeGitHub(t, nil)

	_, err := newClient(gh.URL).Get(context.Background(), "pulse/new.md")

	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v, want an error that contains \"not found\"", err)
	}
}

func TestPutVersionSendsTheVersionItWasGiven(t *testing.T) {
	var put map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			// The file has moved on since the caller read it. A client that
			// looks the sha up here, instead of sending the version it was
			// given, defeats the check.
			json.NewEncoder(w).Encode(map[string]string{"content": "", "encoding": "base64", "sha": "currentsha"})
		case http.MethodPut:
			json.NewDecoder(r.Body).Decode(&put)
			json.NewEncoder(w).Encode(map[string]any{"content": map[string]string{"sha": "newsha"}})
		}
	}))
	defer srv.Close()

	newVersion, err := newClient(srv.URL).PutVersion(context.Background(), "tasks.md", "new body", "oldsha", "update tasks")
	if err != nil {
		t.Fatal(err)
	}
	if put["sha"] != "oldsha" {
		t.Fatalf("sha = %q, want oldsha, the version the caller read", put["sha"])
	}
	raw, _ := base64.StdEncoding.DecodeString(put["content"])
	if string(raw) != "new body" {
		t.Fatalf("content = %q", raw)
	}
	if put["message"] != "update tasks" {
		t.Fatalf("message = %q", put["message"])
	}
	if put["branch"] != "main" {
		t.Fatalf("branch = %q", put["branch"])
	}
	// The new version is the sha GitHub reports for the content it stored.
	if newVersion != "newsha" {
		t.Fatalf("new version = %q, want newsha", newVersion)
	}
}

func TestPutVersionCreatesWhenVersionIsEmpty(t *testing.T) {
	var put map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		case http.MethodPut:
			json.NewDecoder(r.Body).Decode(&put)
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"content":{"sha":"firstsha"}}`))
		}
	}))
	defer srv.Close()

	newVersion, err := newClient(srv.URL).PutVersion(context.Background(), "pulse/new.md", "x", "", "create")
	if err != nil {
		t.Fatal(err)
	}
	if put == nil {
		t.Fatal("no PUT reached the upstream")
	}
	if _, ok := put["sha"]; ok {
		t.Fatal("sha should be absent when creating a new file")
	}
	if newVersion != "firstsha" {
		t.Fatalf("new version = %q, want firstsha", newVersion)
	}
}

func TestPutVersionWithNoVersionRefusesAFileThatExists(t *testing.T) {
	theirs := "the plan someone else wrote\n"
	gh := newFakeGitHub(t, map[string]string{"pulse/plan.md": theirs})

	_, err := newClient(gh.URL).PutVersion(context.Background(), "pulse/plan.md", "my plan\n", "", "create plan")

	if !errors.Is(err, ErrConflict) {
		t.Errorf("err = %v, want ErrConflict: an empty version means create, never replace", err)
	}
	if got := gh.file("pulse/plan.md"); got != theirs {
		t.Errorf("the existing file was replaced:\n%s", got)
	}
}

func TestPutVersionReturnsTheVersionOfWhatItWrote(t *testing.T) {
	gh := newFakeGitHub(t, map[string]string{"tasks.md": "one\n"})
	c := newClient(gh.URL)
	ctx := context.Background()
	_, v1, err := c.GetVersion(ctx, "tasks.md")
	if err != nil {
		t.Fatal(err)
	}

	v2, err := c.PutVersion(ctx, "tasks.md", "two\n", v1, "second")
	if err != nil {
		t.Fatal(err)
	}

	// The returned version is good for the next write, with no read in between.
	if _, err := c.PutVersion(ctx, "tasks.md", "three\n", v2, "third"); err != nil {
		t.Fatalf("a write that names the returned version was refused: %v", err)
	}
	if got := gh.file("tasks.md"); got != "three\n" {
		t.Errorf("file = %q", got)
	}
}

func TestPutVersionReturnsTheVersionAFreshReadReports(t *testing.T) {
	gh := newFakeGitHub(t, nil)
	c := newClient(gh.URL)
	ctx := context.Background()

	created, err := c.PutVersion(ctx, "pulse/new.md", "first\n", "", "create")
	if err != nil {
		t.Fatal(err)
	}

	_, read, err := c.GetVersion(ctx, "pulse/new.md")
	if err != nil {
		t.Fatal(err)
	}
	if created == "" || created != read {
		t.Errorf("PutVersion returned %q, a fresh read reports %q", created, read)
	}
}

func TestPutVersionReportsAStaleVersionAsConflict(t *testing.T) {
	// GitHub answers 409 when the sha is stale, and 422 when a file that
	// exists is written with no sha.
	for _, upstream := range []struct {
		status int
		body   string
		says   string
	}{
		{http.StatusConflict, `{"message":"tasks.md does not match oldsha"}`, "does not match"},
		{http.StatusUnprocessableEntity, `{"message":"Invalid request. \"sha\" wasn't supplied."}`, "wasn't supplied"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, upstream.body, upstream.status)
		}))

		newVersion, err := newClient(srv.URL).PutVersion(context.Background(), "tasks.md", "x", "oldsha", "m")
		srv.Close()

		if !errors.Is(err, ErrConflict) {
			t.Errorf("status %d: err = %v, want ErrConflict", upstream.status, err)
			continue
		}
		if newVersion != "" {
			t.Errorf("status %d: a refused write returned version %q", upstream.status, newVersion)
		}
		// A conflict still says what the upstream answered.
		if msg := err.Error(); !strings.Contains(msg, strconv.Itoa(upstream.status)) || !strings.Contains(msg, upstream.says) {
			t.Errorf("status %d: error should carry status and body, got %v", upstream.status, err)
		}
	}
}

func TestPutVersionSurfacesUpstreamErrorBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"upstream exploded"}`, http.StatusInternalServerError)
	}))
	defer srv.Close()

	_, err := newClient(srv.URL).PutVersion(context.Background(), "tasks.md", "x", "s", "m")

	if err == nil || !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "upstream exploded") {
		t.Fatalf("error should carry status and body, got %v", err)
	}
	if errors.Is(err, ErrConflict) {
		t.Errorf("a server failure was reported as a version conflict: %v", err)
	}
}

// The old Put looked the current sha up itself right before it wrote, which
// let content from an old read replace a newer file. Every write now names
// its version, so that method is gone.
func TestClientHasNoPutThatLooksTheVersionUpItself(t *testing.T) {
	if _, ok := reflect.TypeOf(&Client{}).MethodByName("Put"); ok {
		t.Error("Client has a Put method again; writes must go through PutVersion, which names the version they replace")
	}
}

// ---------- Update ----------

func TestUpdateWritesTheEditedContent(t *testing.T) {
	gh := newFakeGitHub(t, map[string]string{"inbox.md": "- [ ] old\n"})

	wrote, err := Update(context.Background(), newClient(gh.URL), "inbox.md", "claudia: capture", func(old string) (string, bool) {
		return old + "- [ ] new\n", true
	})

	if err != nil || !wrote {
		t.Fatalf("Update = %v, %v, want true and no error", wrote, err)
	}
	if got := gh.file("inbox.md"); got != "- [ ] old\n- [ ] new\n" {
		t.Errorf("file = %q", got)
	}
	if got := gh.commitMessages(); !slices.Equal(got, []string{"claudia: capture"}) {
		t.Errorf("commit messages = %q", got)
	}
}

func TestUpdateGivesAMissingFileToEditAsEmptyAndCreatesIt(t *testing.T) {
	gh := newFakeGitHub(t, nil)
	var seen []string

	wrote, err := Update(context.Background(), newClient(gh.URL), "pulse/score.md", "claudia: score", func(old string) (string, bool) {
		seen = append(seen, old)
		return "# Score\n", true
	})

	if err != nil || !wrote {
		t.Fatalf("Update = %v, %v, want true and no error", wrote, err)
	}
	if !slices.Equal(seen, []string{""}) {
		t.Errorf("edit saw %q, want one call with the empty string", seen)
	}
	if got := gh.file("pulse/score.md"); got != "# Score\n" {
		t.Errorf("file = %q", got)
	}
}

func TestUpdateRetriesAfterAConflictAndKeepsBothChanges(t *testing.T) {
	gh := newFakeGitHub(t, map[string]string{"inbox.md": "- [ ] old\n"})
	// The phone app commits once, after Update's first read and before its
	// first write.
	phoned := false
	gh.otherWriter = func(path, current string) (string, bool) {
		if phoned {
			return "", false
		}
		phoned = true
		return current + "- [ ] from the phone\n", true
	}
	var seen []string

	wrote, err := Update(context.Background(), newClient(gh.URL), "inbox.md", "claudia: capture", func(old string) (string, bool) {
		seen = append(seen, old)
		return old + "- [ ] from the bot\n", true
	})

	if err != nil || !wrote {
		t.Fatalf("Update = %v, %v, want true and no error", wrote, err)
	}
	if got := gh.file("inbox.md"); got != "- [ ] old\n- [ ] from the phone\n- [ ] from the bot\n" {
		t.Errorf("the file must hold both changes, got:\n%s", got)
	}
	// The edit ran a second time, on the content the phone left.
	if !slices.Equal(seen, []string{"- [ ] old\n", "- [ ] old\n- [ ] from the phone\n"}) {
		t.Errorf("edit saw %q", seen)
	}
}

func TestUpdateGivesUpAfterFourAttempts(t *testing.T) {
	gh := newFakeGitHub(t, map[string]string{"tasks.md": "start\n"})
	// A writer that commits before every one of Update's writes.
	gh.otherWriter = func(path, current string) (string, bool) {
		return current + "theirs\n", true
	}
	var seen []string

	wrote, err := Update(context.Background(), newClient(gh.URL), "tasks.md", "m", func(old string) (string, bool) {
		seen = append(seen, old)
		return old + "mine\n", true
	})

	if !errors.Is(err, ErrConflict) || wrote {
		t.Errorf("Update = %v, %v, want false and ErrConflict", wrote, err)
	}
	if got := gh.putRequests(); got != 4 {
		t.Errorf("Update tried to write %d times, want 4", got)
	}
	// Each attempt started from a fresh read.
	want := []string{"start\n", "start\ntheirs\n", "start\ntheirs\ntheirs\n", "start\ntheirs\ntheirs\ntheirs\n"}
	if !slices.Equal(seen, want) {
		t.Errorf("edit saw %q, want %q", seen, want)
	}
	if got := gh.file("tasks.md"); got != "start\ntheirs\ntheirs\ntheirs\ntheirs\n" {
		t.Errorf("the other writer's file was changed:\n%s", got)
	}
}

func TestUpdateWritesNothingWhenEditDeclines(t *testing.T) {
	gh := newFakeGitHub(t, map[string]string{"pulse/contacted.md": "- 2026-12-04 | Tammy Abernethy\n"})

	wrote, err := Update(context.Background(), newClient(gh.URL), "pulse/contacted.md", "m", func(old string) (string, bool) {
		return "this must not be written", false
	})

	if err != nil || wrote {
		t.Errorf("Update = %v, %v, want false and no error", wrote, err)
	}
	if got := gh.putRequests(); got != 0 {
		t.Errorf("Update sent %d writes, want none", got)
	}
	if got := gh.file("pulse/contacted.md"); got != "- 2026-12-04 | Tammy Abernethy\n" {
		t.Errorf("file = %q", got)
	}
}

func TestUpdateReturnsAReadFailureWithoutCallingEdit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"upstream exploded"}`, http.StatusInternalServerError)
	}))
	defer srv.Close()
	called := false

	wrote, err := Update(context.Background(), newClient(srv.URL), "tasks.md", "m", func(old string) (string, bool) {
		called = true
		return "x", true
	})

	if err == nil || wrote {
		t.Errorf("Update = %v, %v, want false and the read error", wrote, err)
	}
	if errors.Is(err, ErrConflict) {
		t.Errorf("a failed read was reported as a version conflict: %v", err)
	}
	if called {
		t.Error("edit ran on a file that could not be read")
	}
}

func TestUpdateReturnsAnOrdinaryWriteFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			json.NewEncoder(w).Encode(map[string]string{"content": "", "encoding": "base64", "sha": "s"})
			return
		}
		http.Error(w, `{"message":"upstream exploded"}`, http.StatusInternalServerError)
	}))
	defer srv.Close()

	wrote, err := Update(context.Background(), newClient(srv.URL), "tasks.md", "m", func(old string) (string, bool) {
		return "x", true
	})

	if err == nil || wrote || !strings.Contains(err.Error(), "500") {
		t.Errorf("Update = %v, %v, want false and an error that carries the status", wrote, err)
	}
	if errors.Is(err, ErrConflict) {
		t.Errorf("a server failure was reported as a version conflict: %v", err)
	}
}

// oneFile is the smallest store Update can work on: it has GetVersion and
// PutVersion, and nothing else.
type oneFile struct {
	content string
	rev     int // 0 means the file does not exist
}

func (f *oneFile) version() string {
	if f.rev == 0 {
		return ""
	}
	return strconv.Itoa(f.rev)
}

func (f *oneFile) GetVersion(context.Context, string) (string, string, error) {
	return f.content, f.version(), nil
}

func (f *oneFile) PutVersion(_ context.Context, path, content, version, _ string) (string, error) {
	if version != f.version() {
		return "", fmt.Errorf("put %s: %w", path, ErrConflict)
	}
	f.content, f.rev = content, f.rev+1
	return f.version(), nil
}

func TestUpdateWorksOnAnyStoreWithGetVersionAndPutVersion(t *testing.T) {
	store := &oneFile{content: "one\n", rev: 1}

	wrote, err := Update(context.Background(), store, "notes.md", "m", func(old string) (string, bool) {
		return old + "two\n", true
	})

	if err != nil || !wrote {
		t.Fatalf("Update = %v, %v, want true and no error", wrote, err)
	}
	if store.content != "one\ntwo\n" {
		t.Errorf("content = %q", store.content)
	}
}

// ---------- content the API did not send ----------
//
// For a file over 1 MB the Contents API answers 200 with the real sha, an
// empty "content", and "encoding": "none". Read as base64, that is an empty
// file at a valid version, and a write derived from it replaces the whole
// file. A read that does not carry base64 content is an error, never empty
// content.

const ledgerPath = "pulse/workout-ledger.md"
const ledgerDoc = "# Workout Ledger\n\n## 2026-11-12 | Day 2: Deceleration\n\nOld entry.\n"

// saysContentWasNotRead reports whether an error names the file and says why
// its content could not be read.
func saysContentWasNotRead(err error, path string) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, path) && (strings.Contains(msg, "encoding") || strings.Contains(msg, "too large"))
}

func TestGetVersionFailsWhenGitHubLeavesTheContentOut(t *testing.T) {
	gh := newFakeGitHub(t, map[string]string{ledgerPath: ledgerDoc})
	gh.leaveContentOut(ledgerPath)

	content, version, err := newClient(gh.URL).GetVersion(context.Background(), ledgerPath)

	if err == nil {
		t.Fatalf("GetVersion reported a %d byte file as content %q at version %q, want an error", len(ledgerDoc), content, version)
	}
	if !saysContentWasNotRead(err, ledgerPath) {
		t.Errorf("the error must name the file and say the content could not be read, got %v", err)
	}
	if content != "" || version != "" {
		t.Errorf("got content %q and version %q with the error, want both empty: a version would let a caller write", content, version)
	}
}

func TestGetFailsWhenGitHubLeavesTheContentOut(t *testing.T) {
	gh := newFakeGitHub(t, map[string]string{ledgerPath: ledgerDoc})
	gh.leaveContentOut(ledgerPath)

	content, err := newClient(gh.URL).Get(context.Background(), ledgerPath)

	if err == nil {
		t.Fatalf("Get reported a %d byte file as content %q, want an error", len(ledgerDoc), content)
	}
	if !saysContentWasNotRead(err, ledgerPath) {
		t.Errorf("the error must name the file and say the content could not be read, got %v", err)
	}
	if content != "" {
		t.Errorf("got content %q with the error", content)
	}
}

// An answer with no "encoding" at all (a submodule or a symlink entry looks
// like this) does not carry base64 content either.
func TestGetVersionFailsWhenTheAnswerNamesNoEncoding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"type": "submodule", "path": "vendor/lib", "sha": "abc"})
	}))
	defer srv.Close()

	content, version, err := newClient(srv.URL).GetVersion(context.Background(), "vendor/lib")

	if err == nil {
		t.Fatalf("GetVersion reported content %q at version %q for an answer that carries no base64 content, want an error", content, version)
	}
	if !saysContentWasNotRead(err, "vendor/lib") {
		t.Errorf("the error must name the file and say the content could not be read, got %v", err)
	}
	if content != "" || version != "" {
		t.Errorf("got content %q and version %q with the error, want both empty", content, version)
	}
}

func TestUpdateLeavesAFileAloneWhenGitHubLeavesItsContentOut(t *testing.T) {
	gh := newFakeGitHub(t, map[string]string{ledgerPath: ledgerDoc})
	gh.leaveContentOut(ledgerPath)
	var seen []string

	wrote, err := Update(context.Background(), newClient(gh.URL), ledgerPath, "claudia: workout 2026-12-04", func(old string) (string, bool) {
		seen = append(seen, old)
		return old + "\n## 2026-12-04 | Day 1: Absolute Force\n", true
	})

	if err == nil || wrote {
		t.Errorf("Update = %v, %v, want false and the read error", wrote, err)
	}
	if err != nil && !saysContentWasNotRead(err, ledgerPath) {
		t.Errorf("the error must name the file and say the content could not be read, got %v", err)
	}
	if len(seen) != 0 {
		t.Errorf("edit ran on content that was never read: it was given %q", seen)
	}
	if got := gh.putRequests(); got != 0 {
		t.Errorf("Update sent %d write(s), want none", got)
	}
	if got := gh.file(ledgerPath); got != ledgerDoc {
		t.Errorf("the file was replaced. It is now:\n%s", got)
	}
}

// A file with zero bytes is not that case: GitHub sends "content": "" with
// "encoding": "base64" and a real sha, and the file reads as empty.
func TestGetVersionReadsAZeroByteFileAsEmptyAtItsRealVersion(t *testing.T) {
	gh := newFakeGitHub(t, map[string]string{"pulse/shopping.md": ""})

	content, version, err := newClient(gh.URL).GetVersion(context.Background(), "pulse/shopping.md")

	if err != nil {
		t.Fatal(err)
	}
	if content != "" || version != blobSHA("") {
		t.Errorf("got content %q at version %q, want empty content at %q", content, version, blobSHA(""))
	}
}

func TestUpdateCanAppendToAZeroByteFile(t *testing.T) {
	gh := newFakeGitHub(t, map[string]string{"pulse/shopping.md": ""})

	wrote, err := Update(context.Background(), newClient(gh.URL), "pulse/shopping.md", "add eggs", func(old string) (string, bool) {
		return old + "- [ ] eggs\n", true
	})

	if err != nil || !wrote {
		t.Fatalf("Update = %v, %v, want true and no error", wrote, err)
	}
	if got := gh.file("pulse/shopping.md"); got != "- [ ] eggs\n" {
		t.Errorf("file = %q", got)
	}
}

func TestListMarksDirectories(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]string{
			{"path": "pulse", "type": "dir"},
			{"path": "tasks.md", "type": "file"},
		})
	}))
	defer srv.Close()

	got, err := newClient(srv.URL).List(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "pulse/" || got[1] != "tasks.md" {
		t.Fatalf("got %v", got)
	}
}
