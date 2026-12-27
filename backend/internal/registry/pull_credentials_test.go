// Source: docklet-next/docs/design/images-updates.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original tests for several credentials of one registry and for its rate limit answers.

package registry

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
)

func TestPullUsesTheCredentialThatReadsTheImage(t *testing.T) {
	db := setupContainerRegistryTestDBInternal(t)
	createTestPullRegistryInternal(t, db, "ghcr.io", "first", "first-token")
	var asked []string
	readable := ""
	daemon := &fakeRegistryDaemonClient{distributionInspectFn: func(_ context.Context, ref string, options client.DistributionInspectOptions) (client.DistributionInspectResult, error) {
		require.Equal(t, "ghcr.io/example/app:1", ref)
		user := decodeRegistryAuthInternal(t, options.EncodedRegistryAuth).Username
		asked = append(asked, user)
		if user != readable {
			return client.DistributionInspectResult{}, errors.New("denied")
		}
		return client.DistributionInspectResult{}, nil
	}}
	svc := NewContainerRegistryService(db, func(context.Context) (RegistryDaemonClient, error) { return daemon, nil }, nil, nil)
	user := func() string {
		t.Helper()
		asked = nil
		auth, err := svc.GetRegistryAuthForImage(t.Context(), "ghcr.io/example/app:1")
		require.NoError(t, err)
		return decodeRegistryAuthInternal(t, auth).Username
	}
	require.Equal(t, "first", user())
	require.Empty(t, asked, "one credential needs no question")

	createTestPullRegistryInternal(t, db, "https://ghcr.io/example", "second", "second-token")
	createTestPullRegistryInternal(t, db, "registry.example.com", "elsewhere", "other-token")
	readable = "first"
	require.Equal(t, "first", user())
	require.Equal(t, []string{"second", "first"}, asked)
	readable = "none"
	require.Equal(t, "second", user(), "the pull itself reports why")

	// Builds, patches and attestations cannot ask; they keep using the last entry.
	all, err := svc.GetAllRegistryAuthConfigs(t.Context())
	require.NoError(t, err)
	require.Equal(t, "second", all["ghcr.io"].Username)
	auth, err := svc.GetRegistryAuthForHost(t.Context(), "ghcr.io")
	require.NoError(t, err)
	require.Equal(t, "second", decodeRegistryAuthInternal(t, auth).Username)
}

func TestAnUnusableCredentialAffectsOnlyItself(t *testing.T) {
	db := setupContainerRegistryTestDBInternal(t)
	createTestPullRegistryInternal(t, db, "ghcr.io", "broken", "x")
	require.NoError(t, db.Model(&ContainerRegistry{}).Where("username = 'broken'").Update("token", "not encrypted").Error)
	createTestPullRegistryInternal(t, db, "registry.example.com", "good", "good-token")
	svc := NewContainerRegistryService(db, nil, nil, nil)
	all, err := svc.GetAllRegistryAuthConfigs(t.Context())
	require.NoError(t, err)
	require.Len(t, all, 1)
	require.Equal(t, "good", all["registry.example.com"].Username)
	auth, err := svc.GetRegistryAuthForImage(t.Context(), "registry.example.com/app:1")
	require.NoError(t, err)
	require.Equal(t, "good", decodeRegistryAuthInternal(t, auth).Username)
	_, err = svc.GetRegistryAuthForImage(t.Context(), "ghcr.io/example/app:1")
	require.Error(t, err, "never anonymous instead")

	createTestPullRegistryInternal(t, db, "ghcr.io", "spare", "spare-token")
	auth, err = svc.GetRegistryAuthForImage(t.Context(), "ghcr.io/example/app:1")
	require.NoError(t, err)
	require.Equal(t, "spare", decodeRegistryAuthInternal(t, auth).Username)
}

func TestRateLimitFollowsTheNamedWait(t *testing.T) {
	for _, tc := range []struct {
		hint            string
		attempts        int
		atLeast, atMost time.Duration
	}{
		{"", 1, 0, 400 * time.Millisecond},
		{": retry-after: 6h0m0s, allowed: 100", 1, 0, 400 * time.Millisecond},
		{": retry-after: 700ms, allowed: 100", 2, 700 * time.Millisecond, 5 * time.Second},
		{": retry-after: 1.2ms, allowed: 100", 2, 300 * time.Millisecond, 5 * time.Second},
	} {
		t.Run(fmt.Sprintf("hint %q", tc.hint), func(t *testing.T) {
			t.Parallel()
			attempts := 0
			daemon := &fakeRegistryDaemonClient{distributionInspectFn: func(context.Context, string, client.DistributionInspectOptions) (client.DistributionInspectResult, error) {
				if attempts++; attempts == 2 {
					return client.DistributionInspectResult{}, errors.New("no such manifest: denied")
				}
				return client.DistributionInspectResult{}, errors.New("toomanyrequests" + tc.hint)
			}}
			svc := NewContainerRegistryService(nil, func(context.Context) (RegistryDaemonClient, error) { return daemon, nil }, nil, nil)
			start := time.Now()
			_, err := svc.InspectImageDigest(t.Context(), "registry.invalid/app:1", nil)
			require.Error(t, err)
			require.Equal(t, tc.attempts, attempts)
			require.GreaterOrEqual(t, time.Since(start), tc.atLeast)
			require.Less(t, time.Since(start), tc.atMost)
			if tc.attempts == 1 {
				require.ErrorContains(t, err, "toomanyrequests")
			}
		})
	}
}
