// Package lifeorg is a server-side client for the files in Merl's
// life-organizer repo, via the GitHub Contents API. It is the storage
// layer the agent's tools operate on.
//
// Other writers (the phone app, scheduled jobs, other sessions) commit to the
// same files. Every write therefore names the version of the file it replaces,
// and GitHub refuses it when the file has moved on. Update is the read, edit,
// write loop built on that.
package lifeorg

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ErrConflict reports a write that named a version the file is no longer at:
// another writer changed the file since it was read, or the write named no
// version and the file exists. Nothing was written. Test for it with errors.Is.
var ErrConflict = errors.New("version conflict")

// errNotFound marks a read of a file that does not exist.
var errNotFound = errors.New("not found")

type Client struct {
	Token  string
	Owner  string
	Repo   string
	Branch string
	// Upstream overrides the GitHub API base URL in tests.
	Upstream string
	// HTTP is the client for upstream calls; http.DefaultClient if nil.
	HTTP *http.Client
}

func (c *Client) upstream() string {
	if c.Upstream != "" {
		return strings.TrimSuffix(c.Upstream, "/")
	}
	return "https://api.github.com"
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

// escapePath escapes each segment but keeps the slashes, which the
// Contents API expects literally.
func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

func (c *Client) contentsURL(path string) string {
	return fmt.Sprintf("%s/repos/%s/%s/contents/%s", c.upstream(), c.Owner, c.Repo, escapePath(path))
}

func (c *Client) do(ctx context.Context, method, u string, body []byte) (int, []byte, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	res, err := c.http().Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return res.StatusCode, b, err
}

// snippet keeps error messages diagnosable without dumping whole bodies.
func snippet(b []byte) string {
	s := string(b)
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}

// Get returns the decoded content of one file. A missing file is an error
// whose text contains "not found".
func (c *Client) Get(ctx context.Context, path string) (string, error) {
	content, _, err := c.read(ctx, path)
	return content, err
}

// GetVersion returns the decoded content of one file and its version, both
// from the same upstream read. The version is opaque (it is the blob sha);
// hand it to PutVersion to replace exactly the content that was read. A
// missing file is not an error: content and version are both empty.
func (c *Client) GetVersion(ctx context.Context, path string) (content, version string, err error) {
	content, version, err = c.read(ctx, path)
	if errors.Is(err, errNotFound) {
		return "", "", nil
	}
	return content, version, err
}

// read is one GET of a file: its content and its blob sha. A missing file is
// errNotFound.
//
// An answer that does not carry base64 content is an error, never an empty
// file. For a file over 1 MB GitHub answers 200 with the real sha, an empty
// content, and encoding "none"; read as base64 that is an empty file at a
// valid version, and a write derived from it replaces the whole file.
func (c *Client) read(ctx context.Context, path string) (string, string, error) {
	status, body, err := c.do(ctx, http.MethodGet, c.contentsURL(path)+"?ref="+url.QueryEscape(c.Branch), nil)
	if err != nil {
		return "", "", fmt.Errorf("get %s: %w", path, err)
	}
	if status == http.StatusNotFound {
		return "", "", fmt.Errorf("get %s: %w", path, errNotFound)
	}
	if status != http.StatusOK {
		return "", "", fmt.Errorf("get %s: status %d: %s", path, status, snippet(body))
	}
	var f struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
		SHA      string `json:"sha"`
	}
	if err := json.Unmarshal(body, &f); err != nil {
		return "", "", fmt.Errorf("get %s: decode: %w", path, err)
	}
	if f.Encoding != "base64" {
		return "", "", fmt.Errorf("get %s: the answer carries no base64 content (encoding %q); GitHub leaves the content out of a file over 1 MB", path, f.Encoding)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
	if err != nil {
		return "", "", fmt.Errorf("get %s: base64: %w", path, err)
	}
	return string(raw), f.SHA, nil
}

// PutVersion writes a file as the replacement of one version of it. version
// is what GetVersion, or an earlier PutVersion, returned for the content this
// write was derived from. An empty version creates the file and never
// replaces one. It returns the version of the content it wrote, which is good
// for the next write with no read in between.
//
// The version is sent as it was given; the client never looks the current
// one up. When the file is no longer at version, GitHub refuses the write and
// the error satisfies errors.Is(err, ErrConflict). GitHub answers 409 for a
// stale sha and 422 for a missing sha on a file that exists, and both mean
// that.
func (c *Client) PutVersion(ctx context.Context, path, content, version, message string) (newVersion string, err error) {
	payload := map[string]string{
		"message": message,
		"content": base64.StdEncoding.EncodeToString([]byte(content)),
		"branch":  c.Branch,
	}
	if version != "" {
		payload["sha"] = version
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("put %s: encode: %w", path, err)
	}
	status, resBody, err := c.do(ctx, http.MethodPut, c.contentsURL(path), body)
	if err != nil {
		return "", fmt.Errorf("put %s: %w", path, err)
	}
	switch status {
	case http.StatusOK, http.StatusCreated:
	case http.StatusConflict, http.StatusUnprocessableEntity:
		return "", fmt.Errorf("put %s: %w: status %d: %s", path, ErrConflict, status, snippet(resBody))
	default:
		return "", fmt.Errorf("put %s: status %d: %s", path, status, snippet(resBody))
	}
	var res struct {
		Content struct {
			SHA string `json:"sha"`
		} `json:"content"`
	}
	if err := json.Unmarshal(resBody, &res); err != nil {
		return "", fmt.Errorf("put %s: written, but the answer did not decode: %w", path, err)
	}
	if res.Content.SHA == "" {
		return "", fmt.Errorf("put %s: written, but the answer has no content sha: %s", path, snippet(resBody))
	}
	return res.Content.SHA, nil
}

// Store is what Update needs from a store: a read that reports the version it
// saw, and a write that names the version it replaces. *Client is one.
type Store interface {
	GetVersion(ctx context.Context, path string) (content, version string, err error)
	PutVersion(ctx context.Context, path, content, version, message string) (newVersion string, err error)
}

// updateAttempts is how many times Update reads, edits, and writes before it
// gives up on a file that keeps changing under it.
const updateAttempts = 4

// Update reads a file, applies edit, and writes the result as the replacement
// of the version it read. A missing file is passed to edit as an empty string
// and is created. When edit returns false, nothing is written and wrote is
// false.
//
// When another writer changes the file between the read and the write, the
// write is refused and Update starts over: it reads the new content and
// applies edit to that, so both changes land. edit can therefore run more than
// once and must decide from the content it is given. After updateAttempts
// refused writes Update returns the conflict; errors.Is(err, ErrConflict)
// holds. A failed read returns before edit runs.
func Update(ctx context.Context, s Store, path, message string, edit func(old string) (next string, ok bool)) (wrote bool, err error) {
	var conflict error
	for range updateAttempts {
		old, version, err := s.GetVersion(ctx, path)
		if err != nil {
			return false, err
		}
		next, ok := edit(old)
		if !ok {
			return false, nil
		}
		_, err = s.PutVersion(ctx, path, next, version, message)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, ErrConflict) {
			return false, err
		}
		conflict = err
	}
	return false, fmt.Errorf("update %s: gave up after %d attempts: %w", path, updateAttempts, conflict)
}

// List returns the entries of a directory; directories carry a trailing "/".
func (c *Client) List(ctx context.Context, dir string) ([]string, error) {
	u := c.contentsURL(strings.TrimSuffix(dir, "/")) + "?ref=" + url.QueryEscape(c.Branch)
	if dir == "" || dir == "." {
		u = fmt.Sprintf("%s/repos/%s/%s/contents?ref=%s", c.upstream(), c.Owner, c.Repo, url.QueryEscape(c.Branch))
	}
	status, body, err := c.do(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", dir, err)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("list %s: status %d: %s", dir, status, snippet(body))
	}
	var entries []struct {
		Path string `json:"path"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("list %s: decode: %w", dir, err)
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.Type == "dir" {
			out = append(out, e.Path+"/")
		} else {
			out = append(out, e.Path)
		}
	}
	return out, nil
}
