// Source: docklet-next/issues/604
// Revision: d5a34706618a2747080233279d44053774c44664
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original configured-service provenance gate.

package updater

import (
	"context"
	"github.com/containerd/errdefs"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate/children/identity"
	"strings"
)

func (s *UpdaterService) beginLocalImageCheck(ctx context.Context) context.Context {
	if c, err := s.DockerClient(ctx); err == nil {
		return identity.BeginOperation(ctx, c)
	}
	return ctx
}

func (s *UpdaterService) projectLocalImage(ctx context.Context, ref string) (local, missing bool) {
	if strings.Contains(ref, "@") {
		return false, false
	}
	c, err := s.DockerClient(ctx)
	if err != nil {
		return false, false
	}
	ctx = identity.BeginOperation(ctx, c)
	img, err := c.ImageInspect(ctx, ref)
	if errdefs.IsNotFound(err) {
		return false, true
	}
	return err == nil && !imageupdate.ServiceRegistrySource(ctx, c, img.InspectResponse, ref), false
}

func (s *UpdaterService) classifyLocalProjectImage(ctx context.Context, ref string, record *imageupdate.ImageUpdateRecord) bool {
	local, missing := s.projectLocalImage(ctx, ref)
	if !local && !missing {
		return false
	}
	record.UpdateType = imageupdate.UpdateTypeLocal
	if missing {
		record.UpdateType = imageupdate.UpdateTypeNotPulled
	}
	return true
}
