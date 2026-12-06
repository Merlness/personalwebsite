package lifeorg

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeGitHub is an in-memory stand-in for the part of the GitHub Contents API
// the client uses: GET and PUT on /repos/{owner}/{repo}/contents/{path}. It
// keeps one content per path. A GET answers with the content as base64 and
// its blob sha. A PUT is held to GitHub's rule: the sha in the body must name
// the version being replaced (409 when it does not), and a file that exists
// cannot be written without one (422).
type fakeGitHub struct {
	t *testing.T
	// URL is the base URL to give the client as its Upstream.
	URL string

	mu       sync.Mutex
	files    map[string]string
	puts     int      // every PUT request, the refused ones too
	messages []string // the commit messages of the accepted PUTs, in order
	// contentLeftOut holds the paths whose GET answers the way GitHub answers
	// for a file over 1 MB. See leaveContentOut.
	contentLeftOut map[string]bool

	// otherWriter, when set, gets a turn at the start of every PUT, before the
	// sha check. It plays another client (the phone app, a scheduled job) that
	// may commit first. It receives the file as it is and returns the content
	// it commits, or false to do nothing.
	otherWriter func(path, current string) (theirs string, commits bool)
}

const fakeGitHubContents = "/repos/Merlness/life-organizer/contents/"

func newFakeGitHub(t *testing.T, files map[string]string) *fakeGitHub {
	t.Helper()
	gh := &fakeGitHub{t: t, files: map[string]string{}, contentLeftOut: map[string]bool{}}
	for p, c := range files {
		gh.files[p] = c
	}
	srv := httptest.NewServer(http.HandlerFunc(gh.serve))
	t.Cleanup(srv.Close)
	gh.URL = srv.URL
	return gh
}

// blobSHA is the sha git gives a file content, which is what the Contents
// API reports as "sha".
func blobSHA(content string) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00%s", len(content), content)
	return hex.EncodeToString(h.Sum(nil))
}

// wrapped is base64 with a line break every 60 characters, as GitHub sends it.
// A zero-byte file is the empty string.
func wrapped(content string) string {
	if content == "" {
		return ""
	}
	enc := base64.StdEncoding.EncodeToString([]byte(content))
	var b strings.Builder
	for len(enc) > 60 {
		b.WriteString(enc[:60] + "\n")
		enc = enc[60:]
	}
	b.WriteString(enc + "\n")
	return b.String()
}

func (gh *fakeGitHub) answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func (gh *fakeGitHub) serve(w http.ResponseWriter, r *http.Request) {
	gh.mu.Lock()
	defer gh.mu.Unlock()

	if r.Header.Get("Authorization") != "Bearer tok" {
		gh.t.Errorf("%s %s: missing auth header", r.Method, r.URL.Path)
	}
	path, ok := strings.CutPrefix(r.URL.Path, fakeGitHubContents)
	if !ok {
		gh.t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		gh.answer(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		content, exists := gh.files[path]
		if !exists {
			gh.answer(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
			return
		}
		if gh.contentLeftOut[path] {
			gh.answer(w, http.StatusOK, map[string]any{
				"type": "file", "path": path, "size": len(content),
				"sha": blobSHA(content), "encoding": "none", "content": "",
			})
			return
		}
		gh.answer(w, http.StatusOK, map[string]any{
			"type": "file", "path": path, "size": len(content),
			"sha": blobSHA(content), "encoding": "base64", "content": wrapped(content),
		})

	case http.MethodPut:
		gh.puts++
		var body struct {
			Message string `json:"message"`
			Content string `json:"content"`
			Branch  string `json:"branch"`
			SHA     string `json:"sha"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			gh.answer(w, http.StatusBadRequest, map[string]string{"message": "Problems parsing JSON"})
			return
		}
		raw, err := base64.StdEncoding.DecodeString(body.Content)
		if err != nil {
			gh.answer(w, http.StatusUnprocessableEntity, map[string]string{"message": "content is not valid Base64"})
			return
		}
		if gh.otherWriter != nil {
			if theirs, commits := gh.otherWriter(path, gh.files[path]); commits {
				gh.files[path] = theirs
			}
		}
		current, exists := gh.files[path]
		switch {
		case !exists && body.SHA != "":
			// This fake does not model a file that was deleted after it was read.
			gh.t.Errorf("PUT %s names sha %s, but the file does not exist", path, body.SHA)
			gh.answer(w, http.StatusInternalServerError, map[string]string{"message": "not modeled"})
			return
		case exists && body.SHA == "":
			gh.answer(w, http.StatusUnprocessableEntity, map[string]string{"message": "Invalid request.\n\n\"sha\" wasn't supplied."})
			return
		case exists && body.SHA != blobSHA(current):
			gh.answer(w, http.StatusConflict, map[string]string{"message": path + " does not match " + body.SHA})
			return
		}
		gh.files[path] = string(raw)
		gh.messages = append(gh.messages, body.Message)
		status := http.StatusOK
		if !exists {
			status = http.StatusCreated
		}
		gh.answer(w, status, map[string]any{
			"content": map[string]string{"type": "file", "path": path, "sha": blobSHA(string(raw))},
			"commit":  map[string]string{"message": body.Message},
		})

	default:
		gh.t.Errorf("unexpected method: %s %s", r.Method, r.URL.Path)
		gh.answer(w, http.StatusMethodNotAllowed, map[string]string{"message": "Method Not Allowed"})
	}
}

// file returns the content stored at path, or "" when there is none.
func (gh *fakeGitHub) file(path string) string {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	return gh.files[path]
}

// commit is another writer saving path directly, outside the client under test.
func (gh *fakeGitHub) commit(path, content string) {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	gh.files[path] = content
}

// leaveContentOut makes every GET of path answer the way GitHub answers for a
// file larger than 1 MB: the real sha and size, an empty "content", and
// "encoding": "none". The file itself stays as it is, and a PUT that names
// its sha is still accepted.
func (gh *fakeGitHub) leaveContentOut(path string) {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	gh.contentLeftOut[path] = true
}

// putRequests is how many PUTs the fake received, refused ones included.
func (gh *fakeGitHub) putRequests() int {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	return gh.puts
}

// commitMessages are the messages of the PUTs the fake accepted, in order.
func (gh *fakeGitHub) commitMessages() []string {
	gh.mu.Lock()
	defer gh.mu.Unlock()
	return append([]string{}, gh.messages...)
}
