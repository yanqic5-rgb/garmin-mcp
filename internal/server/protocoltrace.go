package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
)

// ProtocolTraceEnv enables a metadata-only trace of MCP protocol traffic.
const ProtocolTraceEnv = "GARMIN_MCP_PROTOCOL_TRACE"

// protocolMethods are the methods whose error text is safe to log: they carry
// no Garmin data. Anything else (tools/call above all) logs only the error code.
var protocolMethods = map[string]bool{
	"initialize": true, "notifications/initialized": true, "tools/list": true,
	"server/discover": true, "ping": true,
}

// traceProtocol logs, per request: HTTP method, the JSON-RPC method, the
// protocol version header and _meta version, whether a session ID and a
// Mcp-Protocol-Version header were sent, the response status and content type,
// and the JSON-RPC error code. It never logs bodies, headers' values (other
// than the protocol version), tool arguments or results.
func traceProtocol(next http.Handler) http.Handler {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpcMethod, metaVersion string
		if r.Method == http.MethodPost && r.Body != nil {
			body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(body), r.Body))
			var req struct {
				Method string `json:"method"`
				Params struct {
					Meta map[string]json.RawMessage `json:"_meta"`
				} `json:"params"`
			}
			if json.Unmarshal(body, &req) == nil {
				rpcMethod = req.Method
				for k, v := range req.Params.Meta {
					if strings.HasSuffix(k, "protocolVersion") {
						_ = json.Unmarshal(v, &metaVersion)
					}
				}
			}
		}
		rec := &traceWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		attrs := []any{
			"http_method", r.Method,
			"rpc_method", rpcMethod,
			"protocol_header", r.Header.Get("Mcp-Protocol-Version"),
			"meta_version", metaVersion,
			"has_session", r.Header.Get("Mcp-Session-Id") != "",
			"status", rec.status,
			"content_type", rec.Header().Get("Content-Type"),
		}
		if code, msg, ok := rec.rpcError(); ok {
			attrs = append(attrs, "rpc_error_code", code)
			if protocolMethods[rpcMethod] {
				attrs = append(attrs, "rpc_error", msg)
			}
		}
		log.Warn("mcp-trace", attrs...)
	})
}

type traceWriter struct {
	http.ResponseWriter
	status int
	head   []byte
}

func (t *traceWriter) WriteHeader(code int) { t.status = code; t.ResponseWriter.WriteHeader(code) }

func (t *traceWriter) Write(p []byte) (int, error) {
	if room := 4096 - len(t.head); room > 0 {
		t.head = append(t.head, p[:min(room, len(p))]...)
	}
	return t.ResponseWriter.Write(p)
}

func (t *traceWriter) Flush() {
	if f, ok := t.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (t *traceWriter) Unwrap() http.ResponseWriter { return t.ResponseWriter }

// rpcError extracts the JSON-RPC error code and message from the first bytes
// of a JSON or SSE response. The message is cut to 160 characters.
func (t *traceWriter) rpcError() (int, string, bool) {
	body := t.head
	if i := bytes.Index(body, []byte("data:")); i >= 0 {
		body = bytes.TrimSpace(body[i+5:])
		if j := bytes.IndexByte(body, '\n'); j >= 0 {
			body = body[:j]
		}
	}
	var resp struct {
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &resp) != nil || resp.Error == nil {
		return 0, "", false
	}
	msg := resp.Error.Message
	if len(msg) > 160 {
		msg = msg[:160]
	}
	return resp.Error.Code, msg, true
}
