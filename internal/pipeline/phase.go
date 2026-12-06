package pipeline

// Phase is a fixed pipeline slot. Stages are sorted by Phase then registration order.
type Phase int

const (
	PhaseAuthenticate Phase = 200 // workstream B
	PhaseTransport    Phase = 400 // workstream A
	PhaseAuthorize    Phase = 500 // workstream B
	PhaseExtensions   Phase = 600 // workstream C
)
