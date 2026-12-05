package claudia

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// sorterAgainst runs the real ClaudeSorter against a stand-in for the API and
// returns the request body it sent.
func sorterAgainst(t *testing.T, reply string) (*ClaudeSorter, *map[string]any) {
	t.Helper()
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Errorf("request body is not JSON: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	client := anthropic.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test-key"), option.WithMaxRetries(0))
	return &ClaudeSorter{Client: client}, &got
}

func apiReply(stop string, blocks string) string {
	return `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5","content":[` + blocks +
		`],"stop_reason":"` + stop + `","stop_sequence":null,"usage":{"input_tokens":10,"output_tokens":10}}`
}

func TestClaudeSorterRequestAndReply(t *testing.T) {
	// Read by type: even with thinking off, the answer is found by block
	// type, never by position.
	answer := `{\"kind\":\"person\",\"person\":\"Jesse Huston\",\"text\":\"Jesse asks about the 18th\",\"follow_up\":\"\",\"done\":false}`
	sorter, got := sorterAgainst(t, apiReply("end_turn",
		`{"type":"thinking","thinking":"","signature":"sig"},{"type":"text","text":"`+answer+`"}`))

	route, err := sorter.Sort(context.Background(), "from LinkedIn", []Image{
		{MediaType: "image/png", Data: []byte{1, 2, 3}},
		{MediaType: "application/pdf", Data: []byte{9}}, // not an image: left out
	})
	if err != nil {
		t.Fatal(err)
	}
	if route.Kind != KindPerson || route.Person != "Jesse Huston" || route.Text != "Jesse asks about the 18th" {
		t.Errorf("route = %+v", route)
	}

	req := *got
	if req["model"] != DefaultSortModel {
		t.Errorf("model = %v", req["model"])
	}
	oc, _ := req["output_config"].(map[string]any)
	if oc["effort"] != "low" {
		t.Errorf("effort = %v, want low", oc["effort"])
	}
	format, _ := oc["format"].(map[string]any)
	schema, _ := format["schema"].(map[string]any)
	if format["type"] != "json_schema" || schema["additionalProperties"] != false {
		t.Errorf("output format = %v", format)
	}
	// A fixed-shape answer needs no reasoning: thinking off, a small cap.
	// Claude Haiku 5.5 accepts "disabled" at effort low, medium, or high.
	if req["max_tokens"] != float64(200) {
		t.Errorf("max_tokens = %v, want 200", req["max_tokens"])
	}
	if th, _ := req["thinking"].(map[string]any); th["type"] != "disabled" || len(th) != 1 {
		t.Errorf("thinking = %v, want {type: disabled}", req["thinking"])
	}
	// Nothing the current small model rejects: no sampling knobs, no forced
	// tool.
	for _, banned := range []string{"temperature", "top_p", "top_k", "tool_choice"} {
		if _, ok := req[banned]; ok {
			t.Errorf("request carries %q", banned)
		}
	}
	msgs, _ := req["messages"].([]any)
	content, _ := msgs[0].(map[string]any)["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("content blocks = %d, want one image and the text", len(content))
	}
	if content[0].(map[string]any)["type"] != "image" {
		t.Errorf("first block = %v", content[0])
	}
	text, _ := content[1].(map[string]any)["text"].(string)
	if !strings.Contains(text, "<message>\nfrom LinkedIn\n</message>") {
		t.Errorf("text block = %q", text)
	}
}

func TestClaudeSorterRejectsABadAnswer(t *testing.T) {
	for name, reply := range map[string]string{
		"refusal":      apiReply("refusal", ``),
		"cut off":      apiReply("max_tokens", `{"type":"thinking","thinking":"","signature":"sig"}`),
		"not json":     apiReply("end_turn", `{"type":"text","text":"sure, here you go"}`),
		"unknown kind": apiReply("end_turn", `{"type":"text","text":"{\"kind\":\"delete_everything\",\"person\":\"\",\"text\":\"\",\"follow_up\":\"\",\"done\":false}"}`),
	} {
		sorter, _ := sorterAgainst(t, reply)
		if route, err := sorter.Sort(context.Background(), "hello", nil); err == nil {
			t.Errorf("%s: want an error so the message falls back to the inbox, got %+v", name, route)
		}
	}
}
