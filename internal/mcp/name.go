package mcp

// NameParam returns which params member Mcp-Name must equal for method.
// tools/call and prompts/get use "name".
// resources/read uses "uri".
// tasks/get, tasks/update and tasks/cancel use "taskId".
// Otherwise ("", false): Mcp-Name is never required, including skills/get,
// events/poll and */list.
func NameParam(method string) (param string, required bool) {
	switch method {
	case "tools/call", "prompts/get":
		return "name", true
	case "resources/read":
		return "uri", true
	case "tasks/get", "tasks/update", "tasks/cancel":
		return "taskId", true
	default:
		return "", false
	}
}
