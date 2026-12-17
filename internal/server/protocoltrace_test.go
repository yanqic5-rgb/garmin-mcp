package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTraceWriterRPCError(t *testing.T) {
	w := &traceWriter{ResponseWriter: httptest.NewRecorder()}
	_, _ = w.Write([]byte("event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":-32022,\"message\":\"bad version\"}}\n\n"))
	code, msg, ok := w.rpcError()
	if !ok || code != -32022 || msg != "bad version" {
		t.Fatalf("rpcError = %d %q %v", code, msg, ok)
	}
}

func TestTraceProtocolKeepsBodyForHandler(t *testing.T) {
	var got string
	h := traceProtocol(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
	}))
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body)))
	if got != body {
		t.Fatalf("handler saw %q", got)
	}
}
