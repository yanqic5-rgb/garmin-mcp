package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// newHTTPServer serves what --http serves. No test here calls Garmin, so it
// needs no client.
func newHTTPServer(t *testing.T, extraHosts ...string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(HTTPHandler(NewRemote(nil, "test"), extraHosts))
	t.Cleanup(ts.Close)
	return ts
}

func TestHTTPServesToolsOverStreamableHTTP(t *testing.T) {
	ts := newHTTPServer(t)
	ctx := context.Background()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: ts.URL + MCPPath}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Every tool but garmin_download_activity, which writes on the server's
	// machine and is for local clients only.
	if len(list.Tools) != 25 {
		t.Errorf("tools = %d, want 25", len(list.Tools))
	}
	for _, tool := range list.Tools {
		if tool.Name == "garmin_download_activity" {
			t.Error("garmin_download_activity is served over HTTP")
		}
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is served over HTTP but isn't read-only", tool.Name)
		}
	}
}

// initialize is the first request any client sends; enough to see whether a
// request gets past the host and origin checks.
const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":` +
	`{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`

func post(t *testing.T, ts *httptest.Server, host, origin string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+MCPPath, strings.NewReader(initialize))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if host != "" {
		req.Host = host
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestHTTPHostAndOriginChecks(t *testing.T) {
	ts := newHTTPServer(t, "garmin.example.ts.net", "proxy.example:443", "")
	port := ts.URL[strings.LastIndex(ts.URL, ":")+1:]
	// An empty host sends the test server's own address, 127.0.0.1:<port>.
	cases := []struct {
		host, origin string
		want         int
	}{
		{"", "", http.StatusOK},
		{"localhost:" + port, "", http.StatusOK},
		{"localhost.:" + port, "", http.StatusOK},
		{"[::1]:" + port, "", http.StatusOK},
		{"127.0.0.2:" + port, "", http.StatusOK},
		{"[::ffff:127.0.0.1]:" + port, "", http.StatusOK},
		{"GARMIN.example.ts.net", "", http.StatusOK},
		{"proxy.example", "", http.StatusOK},
		{"evil.example", "", http.StatusForbidden},
		{"", "http://localhost:3000", http.StatusOK},
		{"", "http://[::1]:3000", http.StatusOK},
		{"", "HTTP://LOCALHOST", http.StatusOK},
		{"", "https://garmin.example.ts.net.", http.StatusOK},
		{"", "https://evil.example", http.StatusForbidden},
		{"", "null", http.StatusForbidden},
	}
	for _, tc := range cases {
		hostLabel := tc.host
		if hostLabel == "" {
			hostLabel = "(default 127.0.0.1)"
		}
		t.Run(fmt.Sprintf("host=%s origin=%q", hostLabel, tc.origin), func(t *testing.T) {
			if got := post(t, ts, tc.host, tc.origin); got != tc.want {
				t.Errorf("status = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestValidateAllowedHost(t *testing.T) {
	for _, valid := range []string{"proxy.example", "proxy.example:443", "[fd00::1]", "[fd00::1]:8443", "GARMIN.example.ts.net"} {
		if err := ValidateAllowedHost(valid); err != nil {
			t.Errorf("%q rejected: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "https://proxy.example", "proxy.example/mcp", "proxy example", "--", "-x", "proxy.example:https", "proxy.example:70000"} {
		if err := ValidateAllowedHost(invalid); err == nil {
			t.Errorf("%q accepted", invalid)
		}
	}
}

func TestHTTPServesOnlyTheMCPPath(t *testing.T) {
	ts := newHTTPServer(t)
	resp, err := http.Get(ts.URL + "/other")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

// rpc posts one JSON-RPC request the way a 2026-07-28 client does: no session,
// the protocol version in a header and in _meta, and Mcp-Method set.
func rpc(t *testing.T, ts *httptest.Server, method string, headers map[string]string, body string) (int, http.Header, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+MCPPath, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	text := string(raw)
	if i := strings.Index(text, "data:"); i >= 0 {
		text = strings.TrimSpace(strings.SplitN(text[i+5:], "\n", 2)[0])
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s: response is not JSON: %q", method, raw)
	}
	return resp.StatusCode, resp.Header, out
}

const meta2026 = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
	`"io.modelcontextprotocol/clientCapabilities":{}}`

func TestHTTPDiscoverAdvertises20260728(t *testing.T) {
	ts := newHTTPServer(t)
	status, _, out := rpc(t, ts, "server/discover",
		map[string]string{"Mcp-Protocol-Version": "2026-07-28", "Mcp-Method": "server/discover"},
		`{"jsonrpc":"2.0","id":"openai-mcp-discover","method":"server/discover","params":{`+meta2026+`}}`)
	if status != http.StatusOK || out["error"] != nil {
		t.Fatalf("status %d, response %v", status, out)
	}
	versions, _ := out["result"].(map[string]any)["supportedVersions"].([]any)
	if len(versions) == 0 || versions[0] != "2026-07-28" {
		t.Errorf("supportedVersions = %v, want 2026-07-28 first", versions)
	}
	for _, old := range []string{"2025-11-25", "2025-06-18"} {
		if !slices.Contains(versions, any(old)) {
			t.Errorf("supportedVersions = %v, lost %s", versions, old)
		}
	}
}

func TestHTTPSessionlessToolsList20260728(t *testing.T) {
	ts := newHTTPServer(t)
	status, header, out := rpc(t, ts, "tools/list",
		map[string]string{"Mcp-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/list"},
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{`+meta2026+`}}`)
	if status != http.StatusOK || out["error"] != nil {
		t.Fatalf("status %d, response %v", status, out)
	}
	if id := header.Get("Mcp-Session-Id"); id != "" {
		t.Errorf("sessionless request got session %q", id)
	}
	tools, _ := out["result"].(map[string]any)["tools"].([]any)
	if len(tools) != 25 {
		t.Fatalf("tools = %d, want 25", len(tools))
	}
	for _, raw := range tools {
		tool := raw.(map[string]any)
		schema, _ := tool["inputSchema"].(map[string]any)
		if schema["type"] != "object" {
			t.Errorf("%v: inputSchema type = %v, want object", tool["name"], schema["type"])
		}
	}
}

// Clients that predate 2026-07-28 still open with initialize, then list tools.
func TestHTTPLegacyHandshakeStillWorks(t *testing.T) {
	ts := newHTTPServer(t)
	status, _, out := rpc(t, ts, "initialize", nil, initialize)
	if status != http.StatusOK || out["error"] != nil {
		t.Fatalf("initialize: status %d, response %v", status, out)
	}
	if v := out["result"].(map[string]any)["protocolVersion"]; v != "2025-06-18" {
		t.Errorf("negotiated %v, want 2025-06-18", v)
	}
	status, _, out = rpc(t, ts, "tools/list", map[string]string{"Mcp-Protocol-Version": "2025-06-18"},
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if status != http.StatusOK || out["error"] != nil {
		t.Fatalf("tools/list: status %d, response %v", status, out)
	}
	if tools, _ := out["result"].(map[string]any)["tools"].([]any); len(tools) != 25 {
		t.Errorf("tools = %d, want 25", len(tools))
	}
}
