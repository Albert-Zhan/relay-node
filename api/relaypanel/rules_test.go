package relaypanel

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
)

func TestPanelRuleValidationAndETag(t *testing.T) {
	payload := `[{"id":1,"regex":""}]`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("node_id") != "7" || r.URL.Query().Get("audit_version") != "1" {
			t.Error("missing rule scope/version")
		}
		if r.Header.Get("If-None-Match") != "" {
			t.Error("invalid response cached")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", `"bad"`)
		fmt.Fprintf(w, `{"ok":true,"data":%s}`, payload)
	}))
	defer server.Close()
	client := New(&api.Config{MachineID: 7, APIHost: server.URL, NodeID: 7, Key: "test"})
	for _, value := range []string{`[{"id":1,"regex":"old-style"}]`, `[{"id":1,"regex":""}]`, `[{"id":1,"regex":"   "}]`, `[{"id":1,"regex":"["}]`, `[{"id":1,"regex":"abc","type":0}]`, `[{"id":1,"match_type":"domain","value":"https://example.com","action":"block"}]`, `[{"id":1,"match_type":"domain","value":"example.com","action":"ban"}]`} {
		payload = value
		if _, err := client.GetNodeRule(); err == nil {
			t.Fatal("invalid panel rule accepted", payload)
		}
	}
	payload = `[{"id":1,"match_type":"domain_suffix","value":"example.com","action":"log"}]`
	rules, err := client.GetNodeRule()
	if err != nil || len(*rules) != 1 || !(*rules)[0].Matcher.Match("tcp:a.example.com:443") {
		t.Fatal(rules, err)
	}
	// Unsupported fields must never be silently treated as an empty legacy regex.
	if !strings.Contains(client.eTags["rules"], "bad") {
		t.Fatal("good response was not cached")
	}
}

func TestInvalidRefreshDoesNotOverwritePreviousSlice(t *testing.T) {
	payload := `[{"id":1,"match_type":"regex","value":"original","action":"block"}]`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"ok":true,"data":%s}`, payload)
	}))
	defer server.Close()
	client := New(&api.Config{MachineID: 7, APIHost: server.URL, NodeID: 7, Key: "test"})
	client.LocalRuleList = make([]api.DetectRule, 1, 8)
	client.LocalRuleList[0] = api.DetectRule{ID: -1, Pattern: regexp.MustCompile("local")}
	previous, err := client.GetNodeRule()
	if err != nil {
		t.Fatal(err)
	}
	payload = `[{"id":1,"match_type":"regex","value":"changed","action":"block"},{"id":2,"regex":""}]`
	if _, err := client.GetNodeRule(); err == nil {
		t.Fatal("invalid refresh accepted")
	}
	if !(*previous)[1].Matcher.Match("tcp:original:443") {
		t.Fatal("failed refresh mutated previous rules")
	}
}
