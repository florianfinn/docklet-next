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
// Unproven lists the normalized references with such a consumer.
func RuntimeServiceUpdates(base map[string]*imagetypes.UpdateInfo, services []project.RuntimeService, scoped map[string]*imagetypes.UpdateInfo) (map[string]project.ServiceUpdateInfo, map[string]bool) {
	envelopes := make(map[string]project.ServiceUpdateInfo)
	unproven := make(map[string]bool)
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
		if info == nil || missing[service.Name] {
			unproven[NormalizedImageRef(imageRef)] = true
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
	return envelopes, unproven
}

// DropUnproven removes reference results that some consumer could not prove,
// unless they still report an update.
func DropUnproven(byRef map[string]*imagetypes.UpdateInfo, unproven map[string]bool) map[string]*imagetypes.UpdateInfo {
	for ref, info := range byRef {
		if unproven[NormalizedImageRef(ref)] && (info == nil || !info.HasUpdate) {
			delete(byRef, ref)
		}
	}
	return byRef
}
