// Source: docklet-next/docs/design/image-pulls.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original choice between several credentials of one registry host.

package registry

import (
	"context"
	"slices"
	"time"

	"github.com/moby/moby/client"

	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/registryauth"
)

const pullCredentialTimeout = 20 * time.Second

// credentialForPull returns a credential that reads the image. It asks for the last one first, which is
// the default everywhere else. Without an answer the default is used, and the pull reports the reason.
func (s *ContainerRegistryService) credentialForPull(ctx context.Context, imageRef string, credentials []resolvedRegistryCredential) resolvedRegistryCredential {
	last := credentials[len(credentials)-1]
	dockerClient, err := s.getDockerClientInternal(ctx)
	if err != nil {
		return last
	}
	ctx, cancel := context.WithTimeout(ctx, pullCredentialTimeout)
	defer cancel()
	for _, credential := range slices.Backward(credentials) {
		auth, err := registryauth.EncodeAuthHeader(credential.Username, credential.Token, credential.ServerAddress)
		if err != nil {
			continue
		}
		if _, err := dockerClient.DistributionInspect(ctx, imageRef, client.DistributionInspectOptions{EncodedRegistryAuth: auth}); err == nil {
			return credential
		}
	}
	return last
}
