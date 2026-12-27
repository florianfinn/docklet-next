// Source: getarcaneapp/arcane/types/event/stream.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Mark for container events among the changes.

package event

import "time"

// StreamEvent invalidates event queries after persistence changes.
type StreamEvent struct {
	// Type is "changed"; clients reload their current event query.
	Type string `json:"type"`
	// Containers reports that Docker container events are among the changes: shown container states are outdated.
	Containers bool `json:"containers,omitempty"`
	// Timestamp is when the invalidation was emitted.
	Timestamp time.Time `json:"timestamp"`
}
