// Source: docklet-next/docs/design/images-updates.md
// Revision: 361c54cb8d087b7d531ff8bb4dd1acae82f5f534
// Retrieved: 2026-10-24
// License: Apache-2.0
// Deviations: Original PR1 image and registry safety implementation for issue #229; batch checks deduplicate live references.

package imageupdate

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/distribution/reference"
	"github.com/florianfinn/docklet-next/backend/internal/image/guard"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate/children/identity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	checkDTO "github.com/florianfinn/docklet-next/types/imageupdate"
	"github.com/moby/moby/client"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"go.getarcane.app/updater/refs"
)

// ReadUpdateInfo is the PR1 producer: registry/Docker reads and an observation
// write only. It never invokes the updater, policy apply or notification engine.
func (s *ImageUpdateService) readImageObservation(ctx context.Context, ref string) (*checkDTO.Response, error) {
	if err := guard.ValidateReference(ref); err != nil {
		return nil, err
	}
	return s.readImageObservationAt(ctx, ref, "", nil, false)
}
func (s *ImageUpdateService) readImageObservationAt(ctx context.Context, ref, requested string, descriptor *ocispec.Descriptor, localOnly bool) (*checkDTO.Response, error) {
	observedID := ""
	var native *identity.NativeObservation
	c, clientErr := s.dockerClientInternal(ctx)
	info := &imageDTO.UpdateInfo{ImageRef: ref, CheckTime: time.Now().UTC(), AuthState: "unknown"}
	finish := func() (*checkDTO.Response, error) {
		imageDTO.ProjectUpdate(info)
		// The image-level row is the daemon-default observation; a consumer-bound
		// read is saved only with its consumer (saveConsumerObservation).
		if s.db != nil && !strings.Contains(ref, "@") && requested == "" && descriptor == nil {
			named, e := reference.ParseNormalizedNamed(ref)
			if e != nil {
				return nil, imageDTO.Failure("image.invalid-reference", 400)
			}
			record := ImageUpdateRecord{ID: observedID, ImageID: observedID, Repository: reference.TrimNamed(named).String(), Tag: "latest", CheckTime: info.CheckTime, CurrentVersion: info.CurrentVersion, LatestVersion: &info.LatestVersion, CurrentDigest: &info.CurrentDigest, LatestDigest: &info.LatestDigest, UpdateType: info.UpdateType, HasUpdate: info.HasUpdate, Platform: &info.Platform, AuthMethod: &info.AuthState, UsedCredential: info.UsedCredential, CurrentCreated: info.CurrentCreated, LatestCreated: info.LatestCreated, LatestManifest: new(info.LatestManifest)}
			if native != nil {
				record.SetNativeObservation(*native)
			} else {
				record.Platform = nil
				record.LatestManifest = nil
			}
			if info.Error != "" {
				record.LastError = &info.Error
			}
			if tag, ok := named.(reference.Tagged); ok {
				record.Tag = tag.Tag()
			}
			if observedID == "" {
				// Without a usable local identity, invalidate matching cached eligibility
				// instead of retaining a previous current result under this reference.
				var lastError any
				if info.Error != "" {
					lastError = info.Error
				}
				// Rows with an own result newer than this observation stay (K-6).
				e = s.db.WithContext(ctx).Model(&ImageUpdateRecord{}).Where("repository = ? AND tag = ?", record.Repository, record.Tag).Where("check_time IS NULL OR check_time <= ?", info.CheckTime).Updates(map[string]any{"platform": nil, "current_digest": nil, "latest_digest": nil, "last_error": lastError, "check_time": info.CheckTime, "has_update": false, "update_type": info.UpdateType, "auth_method": info.AuthState, "current_created": nil, "latest_created": nil, "latest_manifest": nil}).Error
			} else if info.State == "local" {
				if e = s.saveLocalObservation(ctx, c, ref, record); e != nil {
					return nil, e
				}
			} else {
				e = s.db.WithContext(ctx).Save(&record).Error
			}
			if e != nil {
				return nil, imageDTO.Failure("update.persistence-failed", 500)
			}
		}
		result := checkDTO.FromInfo(info)
		return result, nil
	}
	skip := func() (*checkDTO.Response, error) {
		return checkDTO.FromInfo(&imageDTO.UpdateInfo{ImageRef: ref, State: "unchecked", AuthState: "unknown"}), nil
	}
	if localOnly && strings.Contains(ref, "@") {
		return skip()
	}
	if clientErr != nil {
		if localOnly {
			return nil, imageDTO.Failure("update.check-unavailable", 503)
		}
		info.Error = "unavailable"
		info.Code = "update.check-unavailable"
		return finish()
	}
	ctx = identity.BeginOperation(ctx, c)
	local, err := c.ImageInspect(ctx, ref)
	if err != nil {
		if localOnly {
			return nil, imageDTO.Failure("update.check-unavailable", 503)
		}
		info.State = "unknown"
		return finish()
	}
	if localOnly && (local.ID == "" || ref == local.ID) {
		return skip()
	}
	observedID = local.ID
	if strings.Contains(ref, "@sha256:") {
		return finish()
	}
	if !identity.RegistrySource(ctx, c, local.InspectResponse, repositoryEvidence(ref, local.RepoDigests)) {
		info.UpdateType = UpdateTypeLocal
		return finish()
	}
	if localOnly {
		return skip()
	}
	resolved, err := identity.Resolve(ctx, c, local.InspectResponse, requested, descriptor)
	if err != nil {
		info.Code = "update.check-unavailable"
		return finish()
	}
	info.Platform = resolved.Platform.String()
	if local.Config != nil {
		info.CurrentVersion = local.Config.Labels["org.opencontainers.image.version"]
	}
	named, err := reference.ParseNormalizedNamed(ref)
	if err != nil {
		return nil, imageDTO.Failure("image.invalid-reference", 400)
	}
	if info.CurrentVersion == "" {
		if tag, ok := named.(reference.Tagged); ok {
			info.CurrentVersion = tag.Tag()
		}
	}
	if s.registryService == nil {
		info.Error = "unavailable"
		return finish()
	}
	next, err := s.registryService.PlatformImage(ctx, ref, resolved.Platform.Registry())
	info.AuthState = next.AuthState
	if err != nil {
		problem := imageDTO.Neutral(err, "update.check-unavailable", 503)
		info.Error = problem.Error()
		info.Code = problem.Problem.Code
		return finish()
	}
	candidate, e := identity.NewCandidate(next.Digest, next.ConfigDigest, resolved.Platform)
	if e != nil {
		info.Code = "update.check-unavailable"
		return finish()
	}
	observation, e := resolved.Observe(candidate)
	if e != nil {
		info.Code = "update.check-unavailable"
		return finish()
	}
	native = &observation
	// Build times are kept only together with this native evidence.
	info.CurrentCreated = resolved.Created
	_, info.CurrentDigest, info.LatestDigest = observation.Storage()
	info.LatestVersion = next.Version
	info.LatestCreated = imageDTO.BuildTime(next.Created)
	info.LatestManifest = next.Digest
	if info.LatestVersion == "" {
		info.LatestVersion = info.CurrentVersion
	}
	imageDTO.ProjectUpdate(info)
	return finish()
}
func (s *ImageUpdateService) ReadUpdateByID(ctx context.Context, id string) (*checkDTO.Response, error) {
	c, err := s.dockerClientInternal(ctx)
	if err != nil {
		return nil, imageDTO.Failure("update.check-unavailable", 503)
	}
	local, err := c.ImageInspect(ctx, id)
	if err != nil {
		return nil, imageDTO.Failure("image.not-found", 404)
	}
	public := guard.PublicTags(local.RepoTags)
	if len(public) == 0 {
		return checkDTO.FromInfo(&imageDTO.UpdateInfo{State: "local", CheckTime: time.Now().UTC(), CheckedAt: time.Now().UTC(), AuthState: "unknown", ImageRef: id}), nil
	}
	sort.Strings(public)
	return s.ReadUpdateInfo(ctx, public[0])
}
func (s *ImageUpdateService) ReadMultiple(ctx context.Context, imageRefs []string) (checkDTO.BatchResponse, error) {
	if len(imageRefs) > 256 {
		return nil, imageDTO.Failure("update.invalid-target", 400)
	}
	ctx = s.BeginCheck(ctx)
	out := checkDTO.BatchResponse{}
	checked := map[string]*checkDTO.Response{}
	for _, ref := range imageRefs {
		key := refs.NormalizeImageUpdateRef(ref)
		if key == "" {
			key = ref
		}
		if cached := checked[key]; cached != nil {
			out[ref] = cached
			continue
		}
		r, err := s.ReadUpdateInfo(ctx, ref)
		if err != nil {
			return nil, err
		}
		out[ref] = r
		checked[key] = r
	}
	return out, nil
}
func (s *ImageUpdateService) ReadAll(ctx context.Context) (checkDTO.BatchResponse, error) {
	c, err := s.dockerClientInternal(ctx)
	if err != nil {
		return nil, imageDTO.Failure("update.check-unavailable", 503)
	}
	items, err := c.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return nil, imageDTO.Failure("update.check-unavailable", 503)
	}
	consumers, err := c.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return nil, imageDTO.Failure("update.check-unavailable", 503)
	}
	refs := filterImageSummariesByContainerOptOutInternal(items.Items, consumers.Items, 0)
	return s.ReadMultiple(ctx, guard.PublicTags(refs))
}
