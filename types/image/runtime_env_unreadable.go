// Source: docklet-next/issues/533
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 detail for a stack runtime action refused because the stack .env is unreadable.

package image

// RuntimeEnvUnreadable explains a runtime.target-unavailable admission refusal: the
// Docklet process (uid, gid) cannot read the target stack's own .env. The file is
// always the stack-relative ".env"; the block stays.
type RuntimeEnvUnreadable struct {
	Code string `json:"code" enum:"project.env-unreadable"`
	File string `json:"file" enum:".env"`
	UID  int    `json:"uid" minimum:"0"`
	GID  int    `json:"gid" minimum:"0"`
}

// NewRuntimeEnvUnreadable is the existing target refusal with the unreadable .env named.
func NewRuntimeEnvUnreadable(uid, gid int) *OperationError {
	problem := Failure("runtime.target-unavailable", 409)
	problem.Problem.EnvUnreadable = &RuntimeEnvUnreadable{Code: "project.env-unreadable", File: ".env", UID: max(uid, 0), GID: max(gid, 0)}
	return problem
}

// SafeRuntimeEnvUnreadable keeps the detail only on runtime.target-unavailable with its fixed code and file.
func SafeRuntimeEnvUnreadable(code string, value *RuntimeEnvUnreadable) *RuntimeEnvUnreadable {
	if code != "runtime.target-unavailable" || value == nil || value.Code != "project.env-unreadable" || value.File != ".env" || value.UID < 0 || value.GID < 0 {
		return nil
	}
	copy := *value
	return &copy
}
