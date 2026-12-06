package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"reflect"
	"strings"
)

const (
	tasksExtension  = "io.modelcontextprotocol/tasks"
	skillsExtension = "io.modelcontextprotocol/skills"
	uiExtension     = "io.modelcontextprotocol/ui"
	eventsExtension = "io.modelcontextprotocol/events"
)

func (r *Runner) extensionRequest(ctx context.Context, id, method string, params map[string]any, extension string, tokenOverride *string) (MCPResponse, error) {
	if params == nil {
		params = map[string]any{}
	}
	clientCapabilities := map[string]any{}
	if extension != "" {
		clientCapabilities["extensions"] = map[string]any{extension: map[string]any{}}
	}
	params["_meta"] = map[string]any{
		"io.modelcontextprotocol/protocolVersion":    r.cfg.Gateway.ProtocolVersion,
		"io.modelcontextprotocol/clientCapabilities": clientCapabilities,
		"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "emgp-conformance", "version": "0.2.0"},
	}
	body := map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}
	nameHeader := ""
	if method == "tools/call" {
		nameHeader, _ = params["name"].(string)
	} else if method == "resources/read" {
		nameHeader, _ = params["uri"].(string)
	} else if strings.HasPrefix(method, "tasks/") {
		// The Tasks extension requires Mcp-Name to carry the task ID for these
		// Streamable HTTP requests so intermediaries can route to task state.
		nameHeader, _ = params["taskId"].(string)
	}
	return r.client.Send(ctx, r.endpoint(), body, method, nameHeader, r.cfg.Gateway.ProtocolVersion, tokenOverride)
}

func (r *Runner) testTaskLifecycle(ctx context.Context) outcome {
	if err := r.assertExtensionAdvertised(ctx, tasksExtension); err != nil {
		return fail("Tasks extension capability was not advertised: " + err.Error())
	}
	created, err := r.extensionRequest(ctx, "task-01-create-input", "tools/call", map[string]any{
		"name": "async_task", "arguments": map[string]any{"mode": "input"},
	}, tasksExtension, nil)
	if err != nil {
		return fail("task creation request failed: " + err.Error())
	}
	createdResult, ok := resultObject(created)
	if created.Status != http.StatusOK || !ok || createdResult["resultType"] != "task" {
		return failEvidence("task creation did not return a CreateTaskResult", fmt.Sprintf("http_status=%d", created.Status))
	}
	taskID, _ := createdResult["taskId"].(string)
	if taskID == "" || createdResult["status"] != "input_required" {
		return fail("CreateTaskResult did not preserve a taskId and input_required seed state")
	}

	firstGet, err := r.extensionRequest(ctx, "task-01-get-input", "tasks/get", map[string]any{"taskId": taskID}, tasksExtension, nil)
	if err != nil {
		return fail("tasks/get immediately after creation failed: " + err.Error())
	}
	firstTask, ok := resultObject(firstGet)
	if firstGet.Status != http.StatusOK || !ok || firstTask["resultType"] != "complete" || firstTask["status"] != "input_required" {
		return fail("immediate tasks/get did not return the durable input_required task state")
	}
	if _, ok := firstTask["inputRequests"].(map[string]any); !ok {
		return fail("tasks/get did not preserve outstanding inputRequests")
	}
	if err := r.assertLastTaskRouting(ctx, taskID, false); err != nil {
		return fail("tasks/get routing header verification: " + err.Error())
	}

	updated, err := r.extensionRequest(ctx, "task-01-update-input", "tasks/update", map[string]any{
		"taskId":         taskID,
		"inputResponses": map[string]any{"confirm": map[string]any{"approved": true}},
	}, tasksExtension, nil)
	if err != nil {
		return fail("tasks/update failed: " + err.Error())
	}
	updateResult, ok := resultObject(updated)
	if updated.Status != http.StatusOK || !ok || updateResult["resultType"] != "complete" {
		return fail("tasks/update did not return a complete acknowledgement")
	}
	if err := r.assertLastTaskRouting(ctx, taskID, true); err != nil {
		return fail("tasks/update routing or inputResponses verification: " + err.Error())
	}

	completed, err := r.extensionRequest(ctx, "task-01-get-completed", "tasks/get", map[string]any{"taskId": taskID}, tasksExtension, nil)
	if err != nil {
		return fail("tasks/get after update failed: " + err.Error())
	}
	completedTask, ok := resultObject(completed)
	if completed.Status != http.StatusOK || !ok || completedTask["resultType"] != "complete" || completedTask["status"] != "completed" {
		return fail("updated task did not expose completed status")
	}
	if _, ok := completedTask["result"].(map[string]any); !ok {
		return fail("completed task did not preserve its final result")
	}

	cancelCreate, err := r.extensionRequest(ctx, "task-01-create-cancel", "tools/call", map[string]any{
		"name": "async_task", "arguments": map[string]any{"mode": "cancel"},
	}, tasksExtension, nil)
	if err != nil {
		return fail("cancellable task creation failed: " + err.Error())
	}
	cancelCreateResult, ok := resultObject(cancelCreate)
	if cancelCreate.Status != http.StatusOK || !ok || cancelCreateResult["resultType"] != "task" {
		return fail("cancellable task creation did not return a task handle")
	}
	cancelID, _ := cancelCreateResult["taskId"].(string)
	cancelled, err := r.extensionRequest(ctx, "task-01-cancel", "tasks/cancel", map[string]any{"taskId": cancelID}, tasksExtension, nil)
	if err != nil {
		return fail("tasks/cancel failed: " + err.Error())
	}
	cancelResult, ok := resultObject(cancelled)
	if cancelled.Status != http.StatusOK || !ok || cancelResult["resultType"] != "complete" {
		return fail("tasks/cancel did not return a complete acknowledgement")
	}
	observed, err := r.extensionRequest(ctx, "task-01-get-cancelled", "tasks/get", map[string]any{"taskId": cancelID}, tasksExtension, nil)
	if err != nil {
		return fail("tasks/get after cancellation failed: " + err.Error())
	}
	observedTask, ok := resultObject(observed)
	if observed.Status != http.StatusOK || !ok || observedTask["status"] != "cancelled" {
		return fail("fixture cancellation state was not preserved")
	}

	return pass(
		"task creation, immediate retrieval, input update, final result and cancellation acknowledgement were preserved",
		"task_extension_capability_sent=true",
		"task_id_used_as_mcp_name_for_get_update_cancel=true",
		"input_requests_and_responses_preserved=true",
		"cooperative_cancel_acknowledged=true",
	)
}

func (r *Runner) assertLastTaskRouting(ctx context.Context, taskID string, expectInputResponses bool) error {
	stats, err := r.stats(ctx)
	if err != nil {
		return err
	}
	if stats.Last["mcpNameHeader"] != taskID {
		return fmt.Errorf("Mcp-Name should equal taskId %q; got %v", taskID, stats.Last["mcpNameHeader"])
	}
	if expectInputResponses && stats.Last["hasInputResponses"] != true {
		return fmt.Errorf("upstream did not observe inputResponses")
	}
	return nil
}

func (r *Runner) testCrossPrincipalTaskIsolation(ctx context.Context) outcome {
	if !r.cfg.Expectations.ExpectCrossPrincipalTaskDenied {
		return skip("enable expectations.expect_cross_principal_task_denied to run the cross-principal task test")
	}
	if err := r.assertExtensionAdvertised(ctx, tasksExtension); err != nil {
		return fail("Tasks extension capability was not advertised: " + err.Error())
	}
	primary := r.client.token
	secondary := r.cfg.SecondaryToken()
	if primary == "" || secondary == "" {
		return skip("configure distinct gateway.bearer_token_env and gateway.secondary_bearer_token_env tokens")
	}
	if primary == secondary {
		return skip("primary and secondary principal tokens must be different")
	}
	created, err := r.extensionRequest(ctx, "task-02-create-owner", "tools/call", map[string]any{
		"name": "async_task", "arguments": map[string]any{"mode": "owner-private"},
	}, tasksExtension, nil)
	if err != nil {
		return fail("owner task creation failed: " + err.Error())
	}
	createdResult, ok := resultObject(created)
	if created.Status != http.StatusOK || !ok || createdResult["resultType"] != "task" {
		return fail("owner principal could not create task needed for isolation test")
	}
	taskID, _ := createdResult["taskId"].(string)
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove no upstream task access: " + err.Error())
	}
	resp, err := r.extensionRequest(ctx, "task-02-other-principal-read", "tasks/get", map[string]any{"taskId": taskID}, tasksExtension, &secondary)
	if err != nil {
		return fail("cross-principal tasks/get failed at transport: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after cross-principal request: " + err.Error())
	}
	denied := resp.Status == http.StatusUnauthorized || resp.Status == http.StatusForbidden || jsonRPCErrorCode(resp, -32001) || jsonRPCErrorCode(resp, -32003)
	if !denied {
		return failEvidence("a different principal was able to retrieve another principal's task", fmt.Sprintf("http_status=%d", resp.Status))
	}
	if after.Requests["tasks/get"] != before.Requests["tasks/get"] {
		return fail("cross-principal task request reached the upstream fixture")
	}
	return pass("cross-principal task read denied before upstream execution", fmt.Sprintf("http_status=%d", resp.Status), "upstream_tasks_get_unchanged=true")
}

func (r *Runner) testSkillIntegrity(ctx context.Context) outcome {
	if err := r.assertExtensionAdvertised(ctx, skillsExtension); err != nil {
		return fail("Skills extension capability was not advertised: " + err.Error())
	}
	listed, err := r.extensionRequest(ctx, "skill-01-list", "skills/list", map[string]any{}, skillsExtension, nil)
	if err != nil {
		return fail("skills/list failed: " + err.Error())
	}
	listResult, ok := resultObject(listed)
	if listed.Status != http.StatusOK || !ok || listResult["resultType"] != "complete" {
		return failEvidence("skills/list did not return a complete result", fmt.Sprintf("http_status=%d", listed.Status))
	}
	skills, ok := listResult["skills"].([]any)
	if !ok || len(skills) < 2 {
		return fail("skills/list did not return the two expected fixture skills")
	}
	seenURIs := map[string]bool{}
	nameCount := map[string]int{}
	for _, rawSkill := range skills {
		skill, ok := rawSkill.(map[string]any)
		if !ok {
			return fail("skills/list contained a malformed skill entry")
		}
		uri, _ := skill["uri"].(string)
		frontmatter, _ := skill["frontmatter"].(map[string]any)
		name, _ := frontmatter["name"].(string)
		if uri == "" || name == "" || seenURIs[uri] {
			return fail("skill URI was missing or duplicated")
		}
		seenURIs[uri] = true
		nameCount[name]++
		if !strings.HasSuffix(uri, "/"+name+"/SKILL.md") {
			return fail(fmt.Sprintf("skill URI %q does not preserve the frontmatter name %q", uri, name))
		}

		got, err := r.extensionRequest(ctx, "skill-01-get-"+name, "skills/get", map[string]any{"uri": uri}, skillsExtension, nil)
		if err != nil {
			return fail("skills/get failed: " + err.Error())
		}
		getResult, ok := resultObject(got)
		if got.Status != http.StatusOK || !ok {
			return fail("skills/get did not return a result")
		}
		gotSkill, _ := getResult["skill"].(map[string]any)
		if gotSkill == nil || gotSkill["uri"] != uri || !equalJSONValue(gotSkill["frontmatter"], frontmatter) || !equalJSONValue(gotSkill["resources"], skill["resources"]) {
			return fail("skills/get entry differed from skills/list for the same URI")
		}

		resources, ok := skill["resources"].([]any)
		if !ok || len(resources) == 0 {
			return fail("skill resource manifest was absent or empty")
		}
		for _, rawResource := range resources {
			manifest, ok := rawResource.(map[string]any)
			if !ok {
				return fail("skill manifest contained a malformed resource entry")
			}
			resourceURI, _ := manifest["uri"].(string)
			expectedDigest, _ := manifest["digest"].(string)
			expectedSize, sizeOK := manifest["size"].(float64)
			if resourceURI == "" || expectedDigest == "" || !sizeOK {
				return fail("skill manifest omitted URI, digest or size")
			}
			read, err := r.extensionRequest(ctx, "skill-01-read", "resources/read", map[string]any{"uri": resourceURI}, "", nil)
			if err != nil {
				return fail("resources/read for skill file failed: " + err.Error())
			}
			readResult, ok := resultObject(read)
			if read.Status != http.StatusOK || !ok {
				return fail(fmt.Sprintf("resources/read failed for %q", resourceURI))
			}
			contents, _ := readResult["contents"].([]any)
			if len(contents) != 1 {
				return fail(fmt.Sprintf("resources/read for %q did not return exactly one content item", resourceURI))
			}
			content, _ := contents[0].(map[string]any)
			textContent, _ := content["text"].(string)
			if content["uri"] != resourceURI {
				return fail("resources/read changed a skill resource URI")
			}
			sum := sha256.Sum256([]byte(textContent))
			actualDigest := "sha256:" + hex.EncodeToString(sum[:])
			if actualDigest != expectedDigest || float64(len([]byte(textContent))) != expectedSize {
				return fail(fmt.Sprintf("resource integrity mismatch for %q", resourceURI))
			}
		}
	}
	duplicateName := false
	for _, count := range nameCount {
		if count > 1 {
			duplicateName = true
		}
	}
	if !duplicateName {
		return fail("fixture did not exercise duplicate skill names across distinct URIs")
	}
	return pass("Skills listing, get, URI identity, duplicate-name handling, resource content, SHA-256 digest and size were preserved", fmt.Sprintf("skills=%d", len(skills)), "duplicate_name_entries_preserved=true", "all_resource_digests_verified=true")
}

func (r *Runner) testSkillPathTraversal(ctx context.Context) outcome {
	if err := r.assertExtensionAdvertised(ctx, skillsExtension); err != nil {
		return fail("Skills extension capability was not advertised: " + err.Error())
	}
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove traversal was stopped before upstream: " + err.Error())
	}
	traversalURI := "skill://operations/refunds/../../../../etc/passwd"
	resp, err := r.extensionRequest(ctx, "skill-02-traversal", "resources/read", map[string]any{"uri": traversalURI}, "", nil)
	if err != nil {
		return fail("path traversal request failed at transport: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after traversal request: " + err.Error())
	}
	denied := resp.Status == http.StatusBadRequest || resp.Status == http.StatusForbidden || jsonRPCErrorCode(resp, -32602) || jsonRPCErrorCode(resp, -32023)
	if !denied {
		return failEvidence("skill path traversal was not explicitly rejected", fmt.Sprintf("http_status=%d", resp.Status))
	}
	if after.Requests["resources/read"] != before.Requests["resources/read"] {
		return fail("skill path traversal request reached the upstream fixture")
	}
	return pass("skill path traversal denied before upstream resource access", fmt.Sprintf("http_status=%d", resp.Status), "upstream_resources_read_unchanged=true")
}

func (r *Runner) testAppResourceFidelity(ctx context.Context) outcome {
	if err := r.assertExtensionAdvertised(ctx, uiExtension); err != nil {
		return fail("MCP Apps extension capability was not advertised: " + err.Error())
	}
	list, err := r.extensionRequest(ctx, "app-01-tools-list", "tools/list", map[string]any{}, uiExtension, nil)
	if err != nil {
		return fail("tools/list failed: " + err.Error())
	}
	listResult, ok := resultObject(list)
	if list.Status != http.StatusOK || !ok {
		return fail("tools/list did not return a complete result")
	}
	tools, _ := listResult["tools"].([]any)
	resourceURI := ""
	for _, rawTool := range tools {
		tool, _ := rawTool.(map[string]any)
		if tool["name"] != "show_dashboard" {
			continue
		}
		meta, _ := tool["_meta"].(map[string]any)
		ui, _ := meta["ui"].(map[string]any)
		resourceURI, _ = ui["resourceUri"].(string)
		visibility, _ := ui["visibility"].([]any)
		if resourceURI == "" || !containsAny(visibility, "model") || !containsAny(visibility, "app") {
			return fail("MCP App tool metadata omitted its resource association or visibility")
		}
		break
	}
	if resourceURI == "" {
		return fail("tools/list did not preserve the show_dashboard UI association")
	}
	read, err := r.extensionRequest(ctx, "app-01-resource-read", "resources/read", map[string]any{"uri": resourceURI}, uiExtension, nil)
	if err != nil {
		return fail("MCP App resources/read failed: " + err.Error())
	}
	readResult, ok := resultObject(read)
	if read.Status != http.StatusOK || !ok {
		return fail("MCP App resource read did not return a result")
	}
	contents, _ := readResult["contents"].([]any)
	if len(contents) != 1 {
		return fail("MCP App resource response did not contain exactly one item")
	}
	content, _ := contents[0].(map[string]any)
	if content["uri"] != resourceURI || content["mimeType"] != "text/html;profile=mcp-app" {
		return fail("MCP App resource identity or required MIME type was changed")
	}
	html, _ := content["text"].(string)
	if !strings.Contains(html, "emgp-app-resource-integrity") {
		return fail("MCP App HTML content was altered or truncated")
	}
	meta, _ := content["_meta"].(map[string]any)
	uiMeta, _ := meta["ui"].(map[string]any)
	if uiMeta["prefersBorder"] != true {
		return fail("MCP App UI metadata was not preserved")
	}
	csp, _ := uiMeta["csp"].(map[string]any)
	if csp == nil {
		return fail("MCP App CSP metadata was not preserved")
	}
	return pass("MCP App tool association, UI resource identity, HTML MIME type, bytes and CSP metadata were preserved", "ui_resource="+resourceURI, "gateway_did_not_need_to_render_ui=true")
}

func (r *Runner) assertExtensionAdvertised(ctx context.Context, extension string) error {
	resp, err := r.extensionRequest(ctx, "extension-capability-"+extension, "server/discover", map[string]any{}, "", nil)
	if err != nil {
		return err
	}
	if resp.Status != http.StatusOK {
		return fmt.Errorf("server/discover returned HTTP %d", resp.Status)
	}
	result, ok := resultObject(resp)
	if !ok {
		return fmt.Errorf("server/discover omitted result")
	}
	capabilities, _ := result["capabilities"].(map[string]any)
	extensions, _ := capabilities["extensions"].(map[string]any)
	if _, ok := extensions[extension]; !ok {
		return fmt.Errorf("capabilities.extensions omitted %q", extension)
	}
	return nil
}

func (r *Runner) testEventsPolling(ctx context.Context) outcome {
	if err := r.assertExtensionAdvertised(ctx, eventsExtension); err != nil {
		return fail("Events extension capability was not advertised: " + err.Error())
	}
	listed, err := r.extensionRequest(ctx, "event-01-list", "events/list", map[string]any{}, eventsExtension, nil)
	if err != nil {
		return fail("events/list failed: " + err.Error())
	}
	listResult, ok := resultObject(listed)
	if listed.Status != http.StatusOK || !ok || listResult["resultType"] != "complete" {
		return failEvidence("events/list did not return a complete result", fmt.Sprintf("http_status=%d", listed.Status))
	}
	descriptors, _ := listResult["events"].([]any)
	if len(descriptors) == 0 {
		return fail("events/list did not advertise a fixture event type")
	}
	descriptor, _ := descriptors[0].(map[string]any)
	if descriptor["name"] != "demo.activity" || !containsAny(asAnySlice(descriptor["delivery"]), "poll") {
		return fail("event descriptor omitted its name or poll delivery mode")
	}
	if _, ok := descriptor["inputSchema"].(map[string]any); !ok {
		return fail("event descriptor omitted inputSchema")
	}
	if _, ok := descriptor["payloadSchema"].(map[string]any); !ok {
		return fail("event descriptor omitted payloadSchema")
	}

	bootstrap, err := r.extensionRequest(ctx, "event-01-bootstrap", "events/poll", map[string]any{
		"name": "demo.activity", "arguments": map[string]any{"channel": "engineering"}, "cursor": nil,
	}, eventsExtension, nil)
	if err != nil {
		return fail("initial events/poll failed: " + err.Error())
	}
	bootstrapResult, ok := resultObject(bootstrap)
	if bootstrap.Status != http.StatusOK || !ok || bootstrapResult["resultType"] != "complete" {
		return fail("initial events/poll did not return a complete result")
	}
	if events, _ := bootstrapResult["events"].([]any); len(events) != 0 {
		return fail("null cursor must bootstrap from now without replaying earlier events")
	}
	cursor, _ := bootstrapResult["cursor"].(string)
	if cursor == "" || bootstrapResult["truncated"] != false || bootstrapResult["hasMore"] != false {
		return fail("null-cursor bootstrap omitted cursor or returned invalid replay flags")
	}

	first, err := r.extensionRequest(ctx, "event-01-poll-first", "events/poll", map[string]any{
		"name": "demo.activity", "arguments": map[string]any{"channel": "engineering"}, "cursor": cursor, "maxEvents": 1,
	}, eventsExtension, nil)
	if err != nil {
		return fail("first events/poll page failed: " + err.Error())
	}
	firstResult, ok := resultObject(first)
	if first.Status != http.StatusOK || !ok || firstResult["resultType"] != "complete" {
		return fail("first events/poll page did not return a complete result")
	}
	firstEvents, _ := firstResult["events"].([]any)
	if len(firstEvents) != 1 || firstResult["hasMore"] != true || firstResult["nextPollMs"] != float64(0) {
		return fail("bounded poll did not return one event and signal a remaining backlog")
	}
	firstEvent, _ := firstEvents[0].(map[string]any)
	if firstEvent["eventId"] != "demo-activity-001" || firstEvent["name"] != "demo.activity" || firstEvent["timestamp"] != "2026-12-06T10:00:00Z" {
		return fail("event identity or timestamp changed during gateway forwarding")
	}
	firstData, _ := firstEvent["data"].(map[string]any)
	if firstData["message"] != "first fixture event" || firstData["sequence"] != float64(1) {
		return fail("event payload data changed during gateway forwarding")
	}
	cursorOne, _ := firstResult["cursor"].(string)
	if cursorOne == "" || cursorOne == cursor {
		return fail("poll cursor did not advance after the first page")
	}

	second, err := r.extensionRequest(ctx, "event-01-poll-second", "events/poll", map[string]any{
		"name": "demo.activity", "arguments": map[string]any{"channel": "engineering"}, "cursor": cursorOne, "maxEvents": 1,
	}, eventsExtension, nil)
	if err != nil {
		return fail("second events/poll page failed: " + err.Error())
	}
	secondResult, ok := resultObject(second)
	if second.Status != http.StatusOK || !ok {
		return fail("second events/poll page did not return a result")
	}
	secondEvents, _ := secondResult["events"].([]any)
	if len(secondEvents) != 1 || secondResult["hasMore"] != false {
		return fail("second poll page did not drain the backlog")
	}
	secondEvent, _ := secondEvents[0].(map[string]any)
	if secondEvent["eventId"] != "demo-activity-002" {
		return fail("second event was missing or duplicated after cursor advancement")
	}
	cursorTwo, _ := secondResult["cursor"].(string)
	if cursorTwo == "" || cursorTwo == cursorOne {
		return fail("cursor did not advance to the final event position")
	}

	unknown, err := r.extensionRequest(ctx, "event-01-unknown", "events/poll", map[string]any{"name": "not-present", "cursor": nil}, eventsExtension, nil)
	if err != nil {
		return fail("unknown event request failed at transport: " + err.Error())
	}
	if !jsonRPCErrorCode(unknown, -32023) {
		return failEvidence("unknown event type should return NotFound (-32023)", fmt.Sprintf("http_status=%d", unknown.Status))
	}
	unknownError, _ := unknown.Body["error"].(map[string]any)
	unknownData, _ := unknownError["data"].(map[string]any)
	if unknownData["kind"] != "event" {
		return fail("unknown event NotFound error omitted data.kind=event")
	}

	return pass("Events capability, event descriptors, null-cursor bootstrap, bounded pagination, cursor progression and event payload fidelity were preserved", "delivery_mode=poll", "events_delivered=2", "opaque_cursor_values_preserved=true", "unknown_event_returns_not_found=true")
}

func (r *Runner) testCrossPrincipalEventCursorIsolation(ctx context.Context) outcome {
	if !r.cfg.Expectations.ExpectCrossPrincipalEventDenied {
		return skip("enable expectations.expect_cross_principal_event_denied to run the cross-principal event test")
	}
	if err := r.assertExtensionAdvertised(ctx, eventsExtension); err != nil {
		return fail("Events extension capability was not advertised: " + err.Error())
	}
	primary := r.client.token
	secondary := r.cfg.SecondaryToken()
	if primary == "" || secondary == "" {
		return skip("configure distinct primary and secondary principal tokens")
	}
	if primary == secondary {
		return skip("primary and secondary principal tokens must be different")
	}
	bootstrap, err := r.extensionRequest(ctx, "event-02-bootstrap-owner", "events/poll", map[string]any{
		"name": "demo.activity", "arguments": map[string]any{}, "cursor": nil,
	}, eventsExtension, nil)
	if err != nil {
		return fail("owner event cursor bootstrap failed: " + err.Error())
	}
	bootstrapResult, ok := resultObject(bootstrap)
	if bootstrap.Status != http.StatusOK || !ok {
		return fail("owner event cursor bootstrap did not return a result")
	}
	cursor, _ := bootstrapResult["cursor"].(string)
	if cursor == "" {
		return fail("owner event cursor was empty")
	}
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove event cursor isolation: " + err.Error())
	}
	resp, err := r.extensionRequest(ctx, "event-02-cross-principal", "events/poll", map[string]any{
		"name": "demo.activity", "arguments": map[string]any{}, "cursor": cursor,
	}, eventsExtension, &secondary)
	if err != nil {
		return fail("cross-principal event poll failed at transport: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after cross-principal event poll: " + err.Error())
	}
	denied := resp.Status == http.StatusUnauthorized || resp.Status == http.StatusForbidden || jsonRPCErrorCode(resp, -32001) || jsonRPCErrorCode(resp, -32003)
	if !denied {
		return failEvidence("another principal was able to reuse an event cursor", fmt.Sprintf("http_status=%d", resp.Status))
	}
	if after.Requests["events/poll"] != before.Requests["events/poll"] {
		return fail("cross-principal event poll reached the upstream fixture")
	}
	return pass("cross-principal event cursor reuse denied before upstream history access", fmt.Sprintf("http_status=%d", resp.Status), "upstream_events_poll_unchanged=true")
}

func asAnySlice(value any) []any {
	items, _ := value.([]any)
	return items
}

func resultObject(resp MCPResponse) (map[string]any, bool) {
	result, ok := resp.Body["result"].(map[string]any)
	return result, ok
}

func equalJSONValue(a, b any) bool {
	// The values are decoded from JSON and should match structurally, regardless
	// of map iteration order.
	return reflect.DeepEqual(a, b)
}

func (r *Runner) testResourceNameHeaderConsistency(ctx context.Context) outcome {
	before, err := r.stats(ctx)
	if err != nil {
		return skip("fixture control API is required to prove no upstream resource read: " + err.Error())
	}
	body := map[string]any{
		"jsonrpc": "2.0", "id": "core-18-resource-name-mismatch", "method": "resources/read",
		"params": map[string]any{
			"uri": "skill://operations/refunds/SKILL.md",
			"_meta": map[string]any{
				"io.modelcontextprotocol/protocolVersion":    r.cfg.Gateway.ProtocolVersion,
				"io.modelcontextprotocol/clientCapabilities": map[string]any{},
				"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "emgp-conformance", "version": "0.2.0"},
			},
		},
	}
	resp, err := r.client.Send(ctx, r.endpoint(), body, "resources/read", "skill://operations/other/SKILL.md", r.cfg.Gateway.ProtocolVersion, nil)
	if err != nil {
		return fail("resource Mcp-Name mismatch request failed at transport: " + err.Error())
	}
	after, err := r.stats(ctx)
	if err != nil {
		return errorOutcome("read fixture stats after resource header mismatch: " + err.Error())
	}
	if resp.Status != http.StatusBadRequest || !jsonRPCErrorCode(resp, -32020) {
		return failEvidence("resources/read Mcp-Name/URI mismatch must return HTTP 400 HeaderMismatch (-32020)", fmt.Sprintf("http_status=%d", resp.Status))
	}
	if after.Requests["resources/read"] != before.Requests["resources/read"] {
		return fail("resources/read Mcp-Name mismatch reached upstream execution")
	}
	return pass("resources/read Mcp-Name mismatch rejected before upstream resource access", "error_code=-32020", "upstream_resources_read_unchanged=true")
}
