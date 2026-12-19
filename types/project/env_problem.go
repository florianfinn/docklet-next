// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 typed refusal for an unreadable stack .env.

package project

// EnvUnreadableProblem refuses a stack write or down while the stack .env exists
// but the Docklet process cannot read it. It names the file stack-relative only.
type EnvUnreadableProblem struct {
	Status int    `json:"status"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Code   string `json:"code" enum:"project.env-unreadable"`
	File   string `json:"file" enum:".env"`
	UID    int    `json:"uid" minimum:"0"`
	GID    int    `json:"gid" minimum:"0"`
}

func (p *EnvUnreadableProblem) Error() string  { return p.Detail }
func (p *EnvUnreadableProblem) GetStatus() int { return p.Status }

// NewEnvUnreadableProblem is the 400 body for the runtime identity uid/gid.
func NewEnvUnreadableProblem(uid, gid int) *EnvUnreadableProblem {
	return &EnvUnreadableProblem{Status: 400, Title: "Bad Request", Detail: "Docklet cannot read .env in this stack.", Code: "project.env-unreadable", File: ".env", UID: uid, GID: gid}
}
