// Source: docklet-next/issues/765
// Revision: 289d713c77785b9a06e54418fc64af4e5188f62e
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original executor-owned health wait control.

package activity

// RuntimeHealthSkip is a control answer, independent of workflow settlement.
type RuntimeHealthSkip struct {
	Result string `json:"result" enum:"accepted,refused"`
	Reason string `json:"reason,omitempty" enum:"not-waiting,finished,cancelled,already-requested,unsupported-run,unsupported-agent"`
}

func (r RuntimeHealthSkip) Valid() bool {
	if r.Result == "accepted" {
		return r.Reason == ""
	}
	if r.Result != "refused" {
		return false
	}
	switch r.Reason {
	case "not-waiting", "finished", "cancelled", "already-requested", "unsupported-run", "unsupported-agent":
		return true
	}
	return false
}
