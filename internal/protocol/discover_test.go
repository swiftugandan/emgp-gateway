package protocol_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/mcp"
	"github.com/swiftugandan/emgp-gateway/internal/pipeline"
	"github.com/swiftugandan/emgp-gateway/internal/protocol"
)

func discoverJSON(extensions map[string]any, cacheScope string) []byte {
	result := map[string]any{
		"resultType":        "complete",
		"supportedVersions": []string{proto},
		"ttlMs":             0,
		"cacheScope":        cacheScope,
		"capabilities": map[string]any{
			"tools":      map[string]any{"listChanged": true},
			"extensions": extensions,
		},
		"_meta": map[string]any{
			"io.modelcontextprotocol/serverInfo": map[string]any{"name": "emgp-fixture", "version": "0.2.0"},
		},
	}
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      "core-02",
		"result":  result,
	})
	if err != nil {
		panic(err)
	}
	return body
}

func allOnRoute() *config.Route {
	return &config.Route{
		ID: "fixture",
		Extensions: config.Extensions{
			Tasks:  config.ExtensionToggle{Enabled: true},
			Skills: config.ExtensionToggle{Enabled: true},
			UI:     config.ExtensionToggle{Enabled: true},
			Events: config.EventExtension{Enabled: true, Delivery: []string{"poll"}},
		},
	}
}

func TestDiscoverAppliesOnlyToDiscover(t *testing.T) {
	h := protocol.NewDiscoverFilter(allOnRoute())
	if h.Name() != "protocol.discover" {
		t.Fatal(h.Name())
	}
	if !h.Applies(&pipeline.Exchange{Req: rpc("server/discover", nil)}) {
		t.Fatal("must apply to server/discover")
	}
	if h.Applies(&pipeline.Exchange{Req: rpc("tools/list", nil)}) {
		t.Fatal("must not apply to tools/list")
	}
	if h.Applies(&pipeline.Exchange{}) || h.Applies(nil) {
		t.Fatal("empty exchange")
	}
}

func TestDiscoverKeepsEnabledExtensions(t *testing.T) {
	h := protocol.NewDiscoverFilter(allOnRoute())
	resp := &mcp.Response{HTTPStatus: 200, Raw: discoverJSON(map[string]any{
		"io.modelcontextprotocol/tasks":  map[string]any{},
		"io.modelcontextprotocol/skills": map[string]any{"directoryRead": false},
		"io.modelcontextprotocol/ui":     map[string]any{},
		"io.modelcontextprotocol/events": map[string]any{"delivery": []string{"sse", "poll"}},
		"io.example/unmediated":          map[string]any{},
	}, "private")}
	if err := h.OnResponse(context.Background(), &pipeline.Exchange{Req: rpc("server/discover", nil)}, resp); err != nil {
		t.Fatal(err)
	}
	result, ok, err := resp.Result()
	if err != nil || !ok {
		t.Fatal(err)
	}
	var caps map[string]any
	if err := json.Unmarshal(result["capabilities"], &caps); err != nil {
		t.Fatal(err)
	}
	ext := caps["extensions"].(map[string]any)
	if _, ok := ext["io.example/unmediated"]; ok {
		t.Fatal("unmediated extension leaked")
	}
	for _, k := range []string{
		"io.modelcontextprotocol/tasks",
		"io.modelcontextprotocol/skills",
		"io.modelcontextprotocol/ui",
		"io.modelcontextprotocol/events",
	} {
		if _, ok := ext[k]; !ok {
			t.Fatalf("missing %s", k)
		}
	}
	events := ext["io.modelcontextprotocol/events"].(map[string]any)
	delivery, _ := events["delivery"].([]any)
	if len(delivery) != 1 || delivery[0] != "poll" {
		t.Fatalf("delivery %v", delivery)
	}
	if string(result["cacheScope"]) != `"private"` {
		t.Fatalf("cacheScope mutated %s", result["cacheScope"])
	}
	if string(result["supportedVersions"]) == "" || string(result["ttlMs"]) == "" {
		t.Fatal("dropped versions or ttl")
	}
	var meta map[string]any
	if err := json.Unmarshal(result["_meta"], &meta); err != nil {
		t.Fatal(err)
	}
	info := meta["io.modelcontextprotocol/serverInfo"].(map[string]any)
	if info["name"] != "emgp-fixture" {
		t.Fatalf("serverInfo %v", info)
	}
}

func TestDiscoverStripsDisabledExtensions(t *testing.T) {
	route := allOnRoute()
	route.Extensions.Tasks.Enabled = false
	route.Extensions.UI.Enabled = false
	h := protocol.NewDiscoverFilter(route)
	resp := &mcp.Response{HTTPStatus: 200, Raw: discoverJSON(map[string]any{
		"io.modelcontextprotocol/tasks":  map[string]any{},
		"io.modelcontextprotocol/skills": map[string]any{},
		"io.modelcontextprotocol/ui":     map[string]any{},
		"io.modelcontextprotocol/events": map[string]any{},
	}, "public")}
	if err := h.OnResponse(context.Background(), nil, resp); err != nil {
		t.Fatal(err)
	}
	result, _, err := resp.Result()
	if err != nil {
		t.Fatal(err)
	}
	var caps map[string]any
	if err := json.Unmarshal(result["capabilities"], &caps); err != nil {
		t.Fatal(err)
	}
	ext := caps["extensions"].(map[string]any)
	if _, ok := ext["io.modelcontextprotocol/tasks"]; ok {
		t.Fatal("tasks advertised while disabled")
	}
	if _, ok := ext["io.modelcontextprotocol/ui"]; ok {
		t.Fatal("ui advertised while disabled")
	}
	if _, ok := ext["io.modelcontextprotocol/skills"]; !ok {
		t.Fatal("skills dropped")
	}
	if string(result["cacheScope"]) != `"public"` {
		t.Fatalf("must not change public cacheScope, got %s", result["cacheScope"])
	}
}

func TestDiscoverNeverUpgradesPrivateCacheScope(t *testing.T) {
	h := protocol.NewDiscoverFilter(allOnRoute())
	resp := &mcp.Response{HTTPStatus: 200, Raw: discoverJSON(map[string]any{
		"io.modelcontextprotocol/tasks": map[string]any{},
	}, "private")}
	if err := h.OnResponse(context.Background(), nil, resp); err != nil {
		t.Fatal(err)
	}
	result, _, _ := resp.Result()
	if string(result["cacheScope"]) != `"private"` {
		t.Fatalf("upgraded cacheScope to %s", result["cacheScope"])
	}
}

func TestDiscoverNilRouteStripsAllExtensions(t *testing.T) {
	h := protocol.NewDiscoverFilter(nil)
	resp := &mcp.Response{HTTPStatus: 200, Raw: discoverJSON(map[string]any{
		"io.modelcontextprotocol/tasks": map[string]any{},
	}, "private")}
	if err := h.OnResponse(context.Background(), nil, resp); err != nil {
		t.Fatal(err)
	}
	result, _, _ := resp.Result()
	var caps map[string]any
	_ = json.Unmarshal(result["capabilities"], &caps)
	ext := caps["extensions"].(map[string]any)
	if len(ext) != 0 {
		t.Fatalf("expected no extensions, got %v", ext)
	}
}

func TestDiscoverDropsEventsWithoutPoll(t *testing.T) {
	route := allOnRoute()
	route.Extensions.Events.Delivery = []string{"sse"}
	h := protocol.NewDiscoverFilter(route)
	resp := &mcp.Response{HTTPStatus: 200, Raw: discoverJSON(map[string]any{
		"io.modelcontextprotocol/events": map[string]any{"delivery": []string{"sse"}},
	}, "private")}
	if err := h.OnResponse(context.Background(), nil, resp); err != nil {
		t.Fatal(err)
	}
	result, _, _ := resp.Result()
	var caps map[string]any
	_ = json.Unmarshal(result["capabilities"], &caps)
	ext := caps["extensions"].(map[string]any)
	if _, ok := ext["io.modelcontextprotocol/events"]; ok {
		t.Fatal("events advertised without poll")
	}
}

func TestDiscoverPassthroughOnBadShape(t *testing.T) {
	h := protocol.NewDiscoverFilter(allOnRoute())
	cases := [][]byte{
		[]byte(`{"jsonrpc":"2.0","id":1,"result":{"resultType":"complete"}}`),
		[]byte(`{"jsonrpc":"2.0","id":1,"result":{"capabilities":"nope"}}`),
		[]byte(`{"jsonrpc":"2.0","id":1,"result":{"capabilities":{"tools":{},"extensions":[]}}}`),
		[]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32603,"message":"x"}}`),
		[]byte(`not-json`),
	}
	for i, raw := range cases {
		resp := &mcp.Response{HTTPStatus: 200, Raw: raw}
		if err := h.OnResponse(context.Background(), nil, resp); err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
	}
}

func TestDiscoverEventsDeliveryNotArray(t *testing.T) {
	h := protocol.NewDiscoverFilter(allOnRoute())
	resp := &mcp.Response{HTTPStatus: 200, Raw: discoverJSON(map[string]any{
		"io.modelcontextprotocol/events": map[string]any{"delivery": "sse"},
	}, "private")}
	if err := h.OnResponse(context.Background(), nil, resp); err != nil {
		t.Fatal(err)
	}
	result, _, _ := resp.Result()
	var caps map[string]any
	_ = json.Unmarshal(result["capabilities"], &caps)
	ext := caps["extensions"].(map[string]any)
	if _, ok := ext["io.modelcontextprotocol/events"]; !ok {
		t.Fatal("events dropped when delivery is not an array")
	}
}

func TestDiscoverIgnoresStreamAndEmpty(t *testing.T) {
	h := protocol.NewDiscoverFilter(allOnRoute())
	if err := h.OnResponse(context.Background(), nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.OnResponse(context.Background(), nil, &mcp.Response{Stream: nopCloser{}}); err != nil {
		t.Fatal(err)
	}
}

type nopCloser struct{}

func (nopCloser) Read([]byte) (int, error) { return 0, nil }
func (nopCloser) Close() error             { return nil }
