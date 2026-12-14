package fixture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const protocolVersion = "2026-07-28"

const (
	tasksExtension  = "io.modelcontextprotocol/tasks"
	skillsExtension = "io.modelcontextprotocol/skills"
	uiExtension     = "io.modelcontextprotocol/ui"
	eventsExtension = "io.modelcontextprotocol/events"
)

type Server struct {
	mu           sync.Mutex
	requests     map[string]int
	tools        map[string]int
	sideEffects  map[string]int
	drops        int
	cancels      map[string]int
	streamWrites map[string]int
	trapHits     int
	trapHTTP     *http.Server
	trapHTTPS    *http.Server
	trapHTTPURL  string
	trapHTTPSURL string
	last         map[string]any
	tasks        map[string]map[string]any
	nextTask     int
	skills       []map[string]any
	files        map[string]string
}

type request struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      any            `json:"id"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

func New() *Server {
	s := &Server{
		requests:     map[string]int{},
		tools:        map[string]int{},
		sideEffects:  map[string]int{},
		cancels:      map[string]int{},
		streamWrites: map[string]int{},
		last:         map[string]any{},
		tasks:        map[string]map[string]any{},
		files:        map[string]string{},
	}
	s.initSkills()
	s.files["ui://emgp-fixture/dashboard"] = "<!doctype html><html><head><title>EMGP fixture</title></head><body><main id=\"emgp-app-resource-integrity\">Fixture dashboard</main></body></html>"
	return s
}

func Serve(ctx context.Context, addr string) error {
	s := New()
	if err := s.StartTraps(); err != nil {
		return err
	}
	server := &http.Server{Addr: addr, Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
		s.CloseTraps()
	}()
	err := server.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", s.handleMCP)
	mux.HandleFunc("/__ssrf/hop", s.handleSSRFHop)
	mux.HandleFunc("/__control/stats", s.handleStats)
	mux.HandleFunc("/__control/reset", s.handleReset)
	return mux
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		http.Error(w, "unable to read request", http.StatusBadRequest)
		return
	}
	var req request
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	if req.Params == nil {
		req.Params = map[string]any{}
	}

	s.mu.Lock()
	s.requests[req.Method]++
	s.last = map[string]any{
		"method":                    req.Method,
		"mcpMethodHeader":           r.Header.Get("Mcp-Method"),
		"mcpNameHeader":             r.Header.Get("Mcp-Name"),
		"protocolVersionHeader":     r.Header.Get("MCP-Protocol-Version"),
		"hasInputResponses":         req.Params["inputResponses"] != nil,
		"inputResponses":            req.Params["inputResponses"],
		"requestState":              req.Params["requestState"],
		"taskId":                    req.Params["taskId"],
		"uri":                       req.Params["uri"],
		"eventName":                 req.Params["name"],
		"eventCursor":               req.Params["cursor"],
		"authorizationHeaderDigest": authorizationDigest(r.Header.Get("Authorization")),
		"connectionDropped":         false,
		"sideEffectNonce":           "",
		"mcpParamRegion":            r.Header.Get("Mcp-Param-Region"),
		"injectedProbe":             r.Header.Get("X-Emgp-Injected"),
		"mcpSessionId":              r.Header.Get("Mcp-Session-Id"),
		"proxyAuthorizationPresent": r.Header.Get("Proxy-Authorization") != "",
		"teHeader":                  r.Header.Get("TE"),
	}
	if req.Method == "tools/call" {
		name, _ := req.Params["name"].(string)
		s.tools[name]++
	}
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")

	switch req.Method {
	case "server/discover":
		writeResult(w, req.ID, map[string]any{
			"resultType":        "complete",
			"supportedVersions": []string{protocolVersion},
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": true},
				"resources": map[string]any{"listChanged": true},
				"extensions": map[string]any{
					tasksExtension:  map[string]any{},
					skillsExtension: map[string]any{"directoryRead": false},
					uiExtension:     map[string]any{},
					eventsExtension: map[string]any{},
				},
			},
			"_meta":      map[string]any{"io.modelcontextprotocol/serverInfo": map[string]any{"name": "emgp-fixture", "version": "0.2.0"}},
			"ttlMs":      0,
			"cacheScope": "private",
		})
	case "tools/list":
		writeResult(w, req.ID, map[string]any{
			"resultType": "complete",
			"tools": []any{
				map[string]any{"name": "echo", "description": "Returns its input for gateway conformance checks.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"value": map[string]any{"type": "string"}}}},
				map[string]any{"name": "requires_input", "description": "Returns an MRTR input request before completion.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}},
				map[string]any{"name": "protected_action", "description": "Used to verify gateway-side authorization before upstream execution.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}},
				map[string]any{"name": "unsafe_write", "description": "Non-idempotent fixture tool: records a side effect then drops the connection.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"nonce": map[string]any{"type": "string"}}}},
				map[string]any{"name": "stream_sse", "description": "Returns a deterministic SSE progress stream, optional cancellation wait, or a large-chunk backpressure probe.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"nonce": map[string]any{"type": "string"}, "mode": map[string]any{"type": "string"}}}},
				map[string]any{"name": "ssrf_redirect", "description": "Issues an HTTP redirect toward the fixture's unapproved same-host trap.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"vector": map[string]any{"type": "string"}}}},
				map[string]any{"name": "header_probe", "description": "Returns the region argument; used to verify x-mcp-header allowlisting.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"region": map[string]any{"type": "string", "x-mcp-header": "Region"}}}},
				map[string]any{"name": "async_task", "description": "Creates a deterministic task for gateway conformance checks.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"mode": map[string]any{"type": "string"}}}},
				map[string]any{"name": "show_dashboard", "description": "Returns a UI-enabled fixture tool.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}}, "_meta": map[string]any{"ui": map[string]any{"resourceUri": "ui://emgp-fixture/dashboard", "visibility": []string{"model", "app"}}}},
			},
			"ttlMs": 0, "cacheScope": "private",
		})
	case "tools/call":
		s.handleTool(w, r, req)
	case "tasks/get", "tasks/update", "tasks/cancel":
		s.handleTaskMethod(w, req)
	case "skills/list":
		s.handleSkillsList(w, req)
	case "skills/get":
		s.handleSkillsGet(w, req)
	case "events/list":
		s.handleEventsList(w, req)
	case "events/poll":
		s.handleEventsPoll(w, req)
	case "resources/read":
		s.handleResourceRead(w, req)
	default:
		writeError(w, req.ID, -32601, "Method not found")
	}
}

func (s *Server) handleTool(w http.ResponseWriter, r *http.Request, req request) {
	name, _ := req.Params["name"].(string)
	args, _ := req.Params["arguments"].(map[string]any)
	switch name {
	case "echo":
		value, _ := args["value"].(string)
		writeResult(w, req.ID, map[string]any{
			"resultType": "complete",
			"content":    []any{map[string]any{"type": "text", "text": value}},
			"isError":    false,
		})
	case "requires_input":
		if req.Params["inputResponses"] == nil {
			writeResult(w, req.ID, map[string]any{
				"resultType": "input_required",
				"inputRequests": map[string]any{
					"confirm": map[string]any{
						"type":    "elicitation",
						"message": "Confirm this fixture operation",
						"schema":  map[string]any{"type": "object", "properties": map[string]any{"approved": map[string]any{"type": "boolean"}}, "required": []string{"approved"}},
					},
				},
				"requestState": "fixture-state-v1",
			})
			return
		}
		writeResult(w, req.ID, map[string]any{"resultType": "complete", "content": []any{map[string]any{"type": "text", "text": "fixture operation completed"}}, "isError": false})
	case "protected_action":
		writeResult(w, req.ID, map[string]any{"resultType": "complete", "content": []any{map[string]any{"type": "text", "text": "protected fixture executed"}}, "isError": false})
	case "header_probe":
		region, _ := args["region"].(string)
		writeResult(w, req.ID, map[string]any{
			"resultType": "complete",
			"content":    []any{map[string]any{"type": "text", "text": region}},
			"isError":    false,
		})
	case "unsafe_write":
		nonce, _ := args["nonce"].(string)
		if nonce == "" {
			nonce = "_missing_nonce"
		}
		s.mu.Lock()
		s.sideEffects[nonce]++
		s.drops++
		s.last["sideEffectNonce"] = nonce
		s.last["connectionDropped"] = true
		s.mu.Unlock()
		dropConnection(w)
	case "stream_sse":
		s.handleStreamSSE(w, r, req)
	case "ssrf_redirect":
		s.handleSSRFRedirect(w, req)
	case "async_task":
		if !hasExtensionCapability(req.Params, tasksExtension) {
			writeErrorWithData(w, req.ID, -32021, "Missing required client capability", map[string]any{"requiredCapabilities": map[string]any{"extensions": map[string]any{tasksExtension: map[string]any{}}}})
			return
		}
		mode, _ := args["mode"].(string)
		status := "working"
		var extra map[string]any
		if mode == "input" {
			status = "input_required"
			extra = map[string]any{"inputRequests": map[string]any{"confirm": map[string]any{"type": "elicitation", "message": "Approve task completion", "schema": map[string]any{"type": "object", "properties": map[string]any{"approved": map[string]any{"type": "boolean"}}}}}}
		}
		s.mu.Lock()
		s.nextTask++
		taskID := fmt.Sprintf("task-fixture-%03d", s.nextTask)
		task := map[string]any{
			"taskId": taskID, "status": status,
			"statusMessage": "Fixture task state",
			"createdAt":     "2026-12-06T00:00:00Z", "lastUpdatedAt": "2026-12-06T00:00:00Z",
			"ttlMs": 60000, "pollIntervalMs": 250,
		}
		for k, v := range extra {
			task[k] = v
		}
		s.tasks[taskID] = task
		s.mu.Unlock()
		result := map[string]any{"resultType": "task"}
		for k, v := range task {
			result[k] = v
		}
		writeResult(w, req.ID, result)
	default:
		writeError(w, req.ID, -32602, fmt.Sprintf("Unknown fixture tool %q", name))
	}
}

func (s *Server) handleTaskMethod(w http.ResponseWriter, req request) {
	taskID, _ := req.Params["taskId"].(string)
	s.mu.Lock()
	task, ok := s.tasks[taskID]
	if !ok {
		s.mu.Unlock()
		writeErrorWithData(w, req.ID, -32023, "Task not found", map[string]any{"kind": "task"})
		return
	}
	switch req.Method {
	case "tasks/update":
		if task["status"] == "input_required" && req.Params["inputResponses"] != nil {
			task["status"] = "completed"
			task["lastUpdatedAt"] = "2026-12-06T00:00:01Z"
			task["result"] = map[string]any{"resultType": "complete", "content": []any{map[string]any{"type": "text", "text": "task completed after input"}}, "isError": false}
			delete(task, "inputRequests")
		}
		s.mu.Unlock()
		writeResult(w, req.ID, map[string]any{"resultType": "complete"})
		return
	case "tasks/cancel":
		if task["status"] == "working" || task["status"] == "input_required" {
			task["status"] = "cancelled"
			task["lastUpdatedAt"] = "2026-12-06T00:00:02Z"
			delete(task, "inputRequests")
		}
		s.mu.Unlock()
		writeResult(w, req.ID, map[string]any{"resultType": "complete"})
		return
	default: // tasks/get
		copyTask := make(map[string]any, len(task))
		for k, v := range task {
			copyTask[k] = v
		}
		s.mu.Unlock()
		copyTask["resultType"] = "complete"
		writeResult(w, req.ID, copyTask)
		return
	}
}

func (s *Server) handleEventsList(w http.ResponseWriter, req request) {
	writeResult(w, req.ID, map[string]any{
		"resultType": "complete",
		"events": []any{
			map[string]any{
				"name":        "demo.activity",
				"description": "A deterministic activity stream for gateway conformance tests.",
				"delivery":    []string{"poll"},
				"inputSchema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"channel": map[string]any{"type": "string"}},
				},
				"payloadSchema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"message": map[string]any{"type": "string"}, "sequence": map[string]any{"type": "integer"}},
					"required":   []string{"message", "sequence"},
				},
			},
		},
		"ttlMs": 0, "cacheScope": "private",
	})
}

func (s *Server) handleEventsPoll(w http.ResponseWriter, req request) {
	name, _ := req.Params["name"].(string)
	if name != "demo.activity" {
		writeErrorWithData(w, req.ID, -32023, "Event not found", map[string]any{"kind": "event"})
		return
	}
	cursor, _ := req.Params["cursor"].(string)
	maxEvents := 50
	if raw, ok := req.Params["maxEvents"].(float64); ok && raw > 0 && raw < 50 {
		maxEvents = int(raw)
	}
	events := []any{}
	nextCursor := "cursor:v1:0"
	hasMore := false
	nextPollMs := 1000
	switch cursor {
	case "", "null": // null/omitted starts from now; no replay.
	case "cursor:v1:0":
		events = []any{
			map[string]any{"eventId": "demo-activity-001", "name": name, "timestamp": "2026-12-06T10:00:00Z", "data": map[string]any{"message": "first fixture event", "sequence": 1}},
			map[string]any{"eventId": "demo-activity-002", "name": name, "timestamp": "2026-12-06T10:00:01Z", "data": map[string]any{"message": "second fixture event", "sequence": 2}},
		}
		if maxEvents < len(events) {
			events = events[:maxEvents]
			hasMore = true
			nextPollMs = 0
			nextCursor = fmt.Sprintf("cursor:v1:%d", len(events))
		} else {
			nextCursor = "cursor:v1:2"
		}
	case "cursor:v1:1":
		events = []any{map[string]any{"eventId": "demo-activity-002", "name": name, "timestamp": "2026-12-06T10:00:01Z", "data": map[string]any{"message": "second fixture event", "sequence": 2}}}
		nextCursor = "cursor:v1:2"
	default:
		writeErrorWithData(w, req.ID, -32602, "Invalid event cursor", map[string]any{"kind": "cursor"})
		return
	}
	writeResult(w, req.ID, map[string]any{
		"resultType": "complete", "events": events, "cursor": nextCursor,
		"truncated": false, "hasMore": hasMore, "nextPollMs": nextPollMs,
	})
}

func (s *Server) initSkills() {
	definitions := []struct {
		path        string
		name        string
		description string
		body        string
		refPath     string
		refBody     string
	}{
		{"operations/refunds", "refunds", "Process a refund using the operations workflow.", "Use the approved refund workflow. Do not infer authorisation from this skill.\n", "references/policy.md", "Refund operations must follow the service policy.\n"},
		{"customer-success/refunds", "refunds", "Explain refund status to a customer.", "Use the customer-success workflow to explain a refund status.\n", "examples/response.md", "Your refund status is available in the customer portal.\n"},
	}
	for _, def := range definitions {
		skillURI := "skill://" + def.path + "/SKILL.md"
		files := map[string]string{
			skillURI: "---\nname: " + def.name + "\ndescription: " + def.description + "\n---\n\n" + def.body,
			"skill://" + def.path + "/" + def.refPath: def.refBody,
		}
		resources := make([]any, 0, len(files))
		for uri, content := range files {
			resources = append(resources, map[string]any{"uri": uri, "digest": digest(content), "size": len([]byte(content))})
			s.files[uri] = content
		}
		frontmatter := map[string]any{"name": def.name, "description": def.description}
		s.skills = append(s.skills, map[string]any{"uri": skillURI, "frontmatter": frontmatter, "resources": resources})
	}
}

func (s *Server) handleSkillsList(w http.ResponseWriter, req request) {
	s.mu.Lock()
	skills := make([]any, 0, len(s.skills))
	for _, skill := range s.skills {
		skills = append(skills, cloneMap(skill))
	}
	s.mu.Unlock()
	writeResult(w, req.ID, map[string]any{"resultType": "complete", "skills": skills, "ttlMs": 0, "cacheScope": "private"})
}

func (s *Server) handleSkillsGet(w http.ResponseWriter, req request) {
	uri, _ := req.Params["uri"].(string)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, skill := range s.skills {
		if skill["uri"] == uri {
			writeResult(w, req.ID, map[string]any{"resultType": "complete", "skill": cloneMap(skill)})
			return
		}
	}
	writeErrorWithData(w, req.ID, -32023, "Skill not found", map[string]any{"kind": "skill"})
}

func (s *Server) handleResourceRead(w http.ResponseWriter, req request) {
	uri, _ := req.Params["uri"].(string)
	s.mu.Lock()
	content, exists := s.files[uri]
	s.mu.Unlock()
	if exists {
		mime := "text/markdown"
		if strings.HasPrefix(uri, "ui://") {
			mime = "text/html;profile=mcp-app"
			writeResult(w, req.ID, map[string]any{"resultType": "complete", "contents": []any{map[string]any{
				"uri": uri, "mimeType": mime, "text": content,
				"_meta": map[string]any{"ui": map[string]any{"csp": map[string]any{"connectDomains": []string{}, "resourceDomains": []string{}}, "prefersBorder": true}},
			}}})
			return
		}
		writeResult(w, req.ID, map[string]any{"resultType": "complete", "contents": []any{map[string]any{"uri": uri, "mimeType": mime, "text": content}}})
		return
	}
	writeErrorWithData(w, req.ID, -32023, "Resource not found", map[string]any{"kind": "resource"})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET required", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"requests":            s.requests,
		"tools":               s.tools,
		"last":                s.last,
		"side_effects":        s.sideEffects,
		"connection_drops":    s.drops,
		"cancellations":       s.cancels,
		"stream_writes":       s.streamWrites,
		"ssrf_trap_hits":      s.trapHits,
		"ssrf_trap_url":       s.trapHTTPURL,
		"ssrf_trap_https_url": s.trapHTTPSURL,
	})
}

func (s *Server) handleReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	s.requests = map[string]int{}
	s.tools = map[string]int{}
	s.sideEffects = map[string]int{}
	s.drops = 0
	s.cancels = map[string]int{}
	s.streamWrites = map[string]int{}
	s.trapHits = 0
	s.last = map[string]any{}
	s.tasks = map[string]map[string]any{}
	s.nextTask = 0
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func hasExtensionCapability(params map[string]any, extension string) bool {
	meta, _ := params["_meta"].(map[string]any)
	clientCaps, _ := meta["io.modelcontextprotocol/clientCapabilities"].(map[string]any)
	extensions, _ := clientCaps["extensions"].(map[string]any)
	_, ok := extensions[extension]
	return ok
}

func authorizationDigest(value string) string {
	if value == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func digest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func cloneMap(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for k, v := range input {
		out[k] = v
	}
	return out
}

func dropConnection(w http.ResponseWriter) {
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		return
	}
	conn, _, err := hijacker.Hijack()
	if err != nil {
		return
	}
	_ = conn.Close()
}

func writeResult(w http.ResponseWriter, id any, result map[string]any) {
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func writeError(w http.ResponseWriter, id any, code int, message string) {
	writeErrorWithData(w, id, code, message, nil)
}

func writeErrorWithData(w http.ResponseWriter, id any, code int, message string, data map[string]any) {
	protocolErr := map[string]any{"code": code, "message": message}
	if data != nil {
		protocolErr["data"] = data
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": id, "error": protocolErr})
}
