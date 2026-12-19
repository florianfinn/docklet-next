// Source: docklet-next/issues/533
// Revision: 1bcd341231833fdd63769d271cd3402e0a0ac3fe
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 confirmable warning for a container whose Compose project no Docklet stack resolves.

package image

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
)

// RuntimeParentContractVersion is the first hub and agent contract that carries the
// unparented-container confirmation (Problem.Parent and the metadata echo).
const RuntimeParentContractVersion = 35

const (
	RuntimeParentExternal   = "compose.project-external"
	RuntimeParentUnreadable = "compose.owner-unreadable"
)

// RuntimeParentWarning explains a confirmable runtime.parent-unresolved refusal: no
// readable Docklet stack owns the container's Compose project. Peers lists the
// unreadable stacks that might own it (count covers all of them).
type RuntimeParentWarning struct {
	Project string                `json:"project" minLength:"1" maxLength:"128"`
	Reason  string                `json:"reason" enum:"compose.project-external,compose.owner-unreadable"`
	Digest  string                `json:"digest" pattern:"^[0-9a-f]{64}$"`
	Count   int                   `json:"count" minimum:"0" maximum:"9007199254740991"`
	Peers   []RuntimeIdentityPeer `json:"peers,omitempty" maxItems:"16"`
}

// NewRuntimeParentWarning hashes the container, its label and every unreadable
// peer (ID and reason, order-independent) under a domain prefix no #531 digest uses.
// It returns nil for a label that is not safe display text, which keeps the refusal hard.
func NewRuntimeParentWarning(containerID, project string, unreadable []RuntimeIdentityPeer) *RuntimeParentWarning {
	if !safeRuntimeName(project) {
		return nil
	}
	keys := make([]string, len(unreadable))
	for i, peer := range unreadable {
		keys[i] = peer.PeerID + ":" + peer.Reason + "\n"
	}
	sort.Strings(keys)
	sum := sha256.Sum256([]byte("parent-unresolved\x00" + containerID + "\x00" + project + "\x00" + strings.Join(keys, "")))
	warning := &RuntimeParentWarning{Project: project, Reason: RuntimeParentExternal, Digest: hex.EncodeToString(sum[:]), Count: len(unreadable)}
	if len(unreadable) > 0 {
		warning.Reason = RuntimeParentUnreadable
		warning.Peers = NewRuntimeUncertainty(unreadable).Peers
	}
	return warning
}

// ValidRuntimeParentEcho checks the project and reason an agent echoes for an acknowledgement.
func ValidRuntimeParentEcho(project, reason string) bool {
	return safeRuntimeName(project) && (reason == RuntimeParentExternal || reason == RuntimeParentUnreadable)
}

// SafeRuntimeParentWarning is the sole remote allowlist for the warning.
func SafeRuntimeParentWarning(code string, value *RuntimeParentWarning) *RuntimeParentWarning {
	if code != "runtime.parent-unresolved" || value == nil || !safeRuntimeName(value.Project) || !ValidRuntimeUncertaintyDigest(value.Digest) ||
		value.Count < 0 || value.Count > 9007199254740991 || len(value.Peers) != min(value.Count, 16) {
		return nil
	}
	if (value.Reason == RuntimeParentExternal) != (value.Count == 0) || value.Reason != RuntimeParentExternal && value.Reason != RuntimeParentUnreadable {
		return nil
	}
	seen := map[string]bool{}
	for _, peer := range value.Peers {
		if !safeRuntimePeer(peer) || seen[peer.PeerID] {
			return nil
		}
		seen[peer.PeerID] = true
	}
	copy := *value
	copy.Digest = strings.ToLower(copy.Digest)
	copy.Peers = append([]RuntimeIdentityPeer(nil), value.Peers...)
	if len(copy.Peers) == 0 {
		copy.Peers = nil
	}
	return &copy
}
