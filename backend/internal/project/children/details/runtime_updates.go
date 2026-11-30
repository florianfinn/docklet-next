// Source: docklet-next/issues/647
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original per-service update envelopes for runtime-only projects.

package details

import (
	"strings"

	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
	"github.com/florianfinn/docklet-next/types/project"
)

// RuntimeServiceUpdates gives every monitored runtime service its own update
// envelope. A container's result is its scoped check, else the reference result
// when that applies to the container's platform; otherwise the envelope carries
// no result, so a reader never falls back to another platform's reference entry.
// The proof names, per normalized reference, whether a consumer is unproven and
// whether a proven consumer reports an update.
func RuntimeServiceUpdates(base map[string]*imagetypes.UpdateInfo, services []project.RuntimeService, scoped map[string]*imagetypes.UpdateInfo) (map[string]project.ServiceUpdateInfo, map[string]RefProof) {
	envelopes := make(map[string]project.ServiceUpdateInfo)
	proof := make(map[string]RefProof)
	missing := make(map[string]bool)
	for _, service := range services {
		imageRef := strings.TrimSpace(service.Image)
		if service.Name == "" || service.ContainerID == "" || imageRef == "" || imageref.IsUpdateCheckDisabled(service.ContainerLabels) {
			continue
		}
		info := scoped[service.ContainerID]
		if info == nil {
			if shared := UpdateInfoForRef(base, imageRef); imageupdate.Applies(shared, imageupdate.DescriptorPlatform(service.ImageManifestDescriptor)) {
				info = shared
			}
		}
		// Each consumer's own proof counts in any order; one unproven replica
		// still leaves its service's envelope without a result.
		key := NormalizedImageRef(imageRef)
		state := proof[key]
		state.Unproven = state.Unproven || info == nil
		state.ProvenUpdate = state.ProvenUpdate || (info != nil && info.HasUpdate)
		proof[key] = state
		if info == nil || missing[service.Name] {
			missing[service.Name] = true
			envelopes[service.Name] = project.ServiceUpdateInfo{ImageRef: imageRef}
			continue
		}
		if previous := envelopes[service.Name].UpdateInfo; previous != nil {
			merged := mergeReplicaObservation(info, previous)
			info = &merged
		}
		envelopes[service.Name] = project.ServiceUpdateInfo{ImageRef: imageRef, UpdateInfo: info}
	}
	return envelopes, proof
}

// RefProof is the platform proof of one reference's runtime consumers.
type RefProof struct{ Unproven, ProvenUpdate bool }

// DropUnproven removes reference results that some consumer could not prove,
// unless a proven consumer reports an update.
func DropUnproven(byRef map[string]*imagetypes.UpdateInfo, proof map[string]RefProof) map[string]*imagetypes.UpdateInfo {
	for ref := range byRef {
		if p := proof[NormalizedImageRef(ref)]; p.Unproven && !p.ProvenUpdate {
			delete(byRef, ref)
		}
	}
	return byRef
}
