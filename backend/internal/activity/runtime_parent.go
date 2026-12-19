// Source: docklet-next/issues/533
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 confirmable start, stop and restart of a container whose Compose project no Docklet stack resolves.

package activity

import (
	"context"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	activitytypes "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RuntimeParentState is the fresh evidence for a container whose non-empty
// com.docker.compose.project label no readable stack owns. Acknowledged means the
// request's digest equals Warning.Digest (local) or the agent echoed `unparented`.
// A remote echo carries only project and reason; digest, count and peers stay empty.
type RuntimeParentState struct {
	Warning      imageDTO.RuntimeParentWarning
	Acknowledged bool
}

// runtimeParentWaivable lists the only operations an operator may confirm; recreate,
// redeploy, image update and restore, and every stack operation stay hard.
func runtimeParentWaivable(op RuntimeOperation) bool {
	return op == RuntimeStartContainer || op == RuntimeStopContainer || op == RuntimeRestartContainer
}

// runtimeParentWaived is the one waiver predicate of every check site (HTTP admission,
// durable admission, receiver and executor).
func runtimeParentWaived(op RuntimeOperation, resolved RuntimeResolvedTarget) bool {
	return runtimeParentWaivable(op) && resolved.Target.Kind == "container" && resolved.Parent != nil && resolved.Parent.Acknowledged
}

// runtimeParentRefusal answers nil for a parented or acknowledged target. A waivable
// operation with a fresh warning gets the confirmable problem; all others keep the bare code.
func runtimeParentRefusal(op RuntimeOperation, resolved RuntimeResolvedTarget) error {
	if !resolved.ComposeManaged || resolved.Target.ParentProjectID != nil || runtimeParentWaived(op, resolved) {
		return nil
	}
	if p := resolved.Parent; runtimeParentWaivable(op) && p != nil && !p.Acknowledged {
		if warning := imageDTO.SafeRuntimeParentWarning(string(activitytypes.CodeRuntimeParentUnresolved), &p.Warning); warning != nil {
			problem := imageDTO.Failure(string(activitytypes.CodeRuntimeParentUnresolved), 409)
			problem.Problem.Parent = warning
			return problem
		}
	}
	return &RuntimeTargetError{Code: string(activitytypes.CodeRuntimeParentUnresolved)}
}

// RuntimeParentFromMetadata maps an agent's resolve answer. Only the echo acknowledges;
// a warning alone never does.
func RuntimeParentFromMetadata(metadata activitytypes.RuntimeTargetMetadata) *RuntimeParentState {
	if u := metadata.Unparented; u != nil {
		return &RuntimeParentState{Warning: imageDTO.RuntimeParentWarning{Project: u.Project, Reason: u.Reason}, Acknowledged: true}
	}
	if metadata.Parent != nil {
		return &RuntimeParentState{Warning: *metadata.Parent}
	}
	return nil
}

type runtimeHubContractKey struct{}

// runtimeHubContract35 reports whether the requesting hub decodes the M64 resolve
// details (parent warning, echo, unreadable .env); in-process callers carry none.
func runtimeHubContract35(ctx context.Context) bool {
	version, _ := ctx.Value(runtimeHubContractKey{}).(int)
	return version >= imageDTO.RuntimeParentContractVersion
}

// runtimeParentMetadata adds the warning or the echo for hubs at contract 35 or later.
func runtimeParentMetadata(ctx context.Context, out *activitytypes.RuntimeTargetMetadata, parent *RuntimeParentState) {
	if parent == nil || !runtimeHubContract35(ctx) {
		return
	}
	if parent.Acknowledged {
		out.Unparented = &activitytypes.RuntimeUnparented{Project: parent.Warning.Project, Reason: parent.Warning.Reason}
		return
	}
	warning := parent.Warning
	out.Parent = &warning
}

// runtimeParentEvidenceTx writes the audit message once per run in the admission transaction.
func runtimeParentEvidenceTx(tx *gorm.DB, now time.Time, runID string, parent *RuntimeParentState) error {
	if parent == nil || !parent.Acknowledged {
		return nil
	}
	w := parent.Warning
	payload := database.JSON{"project": w.Project, "reason": w.Reason}
	if w.Count > 0 {
		peers := make([]map[string]any, 0, len(w.Peers))
		for _, peer := range w.Peers {
			peers = append(peers, map[string]any{"name": peer.Name, "reason": peer.Reason, "file": peer.File})
		}
		payload["count"], payload["peers"] = w.Count, peers
	}
	code := string(activitytypes.CodeRuntimeParentAcknowledged)
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&ActivityMessage{BaseModel: database.BaseModel{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(runID+":"+code)).String(), CreatedAt: now, UpdatedAt: new(now)},
		ActivityID: runID, Level: activitytypes.MessageLevelInfo, Code: code, Message: code, Payload: payload}).Error
}

// runtimeParentScopeArgs extends the active-conflict query: an acknowledged unparented
// admission is busy while a stack run named like the label is active on the same registration.
func runtimeParentScopeArgs(c runtimeCanonicalCommandInternal) (string, []any) {
	if c.parent == nil || !c.parent.Acknowledged || c.parent.Warning.Project == "" {
		return "", nil
	}
	return " OR (target_kind = 'stack' AND target_name = ? AND registration_id = ?)", []any{c.parent.Warning.Project, c.command.Store.RegistrationID}
}
