// Source: docklet-next/docs/design/request-limits.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-27
// License: Apache-2.0
// Deviations: Original proofs that forwarded volume files leave nothing on the hub.

package middleware

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	"github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/volume"
)

func requireEmptyTemp(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool {
		entries, err := os.ReadDir(os.TempDir())
		return err == nil && len(entries) == 0
	}, 5*time.Second, 10*time.Millisecond, "a forwarded upload stayed on the hub")
}

func TestForwardedVolumeFilesLeaveNothingOnTheHub(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	received := make(chan []byte, 1)
	agent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- body
	}))
	defer agent.Close()
	readOnly, full := authz.NewPermissionSet(), authz.NewPermissionSet()
	readOnly.AddEnv(proxyTestEnvID, authz.PermVolumesRead)
	full.AddEnv(proxyTestEnvID, authz.PermVolumesRead, authz.PermVolumesUpload, authz.PermVolumesDelete)
	var active atomic.Pointer[authz.PermissionSet]
	active.Store(readOnly)
	allow := func(context.Context, *echo.Context) (*authz.PermissionSet, *user.Actor, bool) {
		return active.Load(), nil, true
	}
	resolve := func(context.Context, string) (string, *string, bool, error) {
		return agent.URL, new("example"), true, nil
	}
	router := echo.New()
	router.Use(NewEnvProxyMiddlewareWithParamAndRegistry("0", "id", resolve, allow, volumeWorkspaceMatcher(), edge.NewTunnelRegistry(), nil))
	router.Any("/api/environments/:id/*", func(c *echo.Context) error { return c.NoContent(http.StatusTeapot) })
	hub := httptest.NewServer(router)
	defer hub.Close()
	c, raw := newProxyVolumeWorkspaceContext(t, []volume.WorkspaceFileChange{{Operation: volume.FileOpRename}}, true)
	put := func(body io.Reader) (int, error) {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodPut, hub.URL+"/api/environments/"+proxyTestEnvID+"/volumes/data/workspace", body)
		require.NoError(t, err)
		request.Header.Set("Content-Type", c.Request().Header.Get("Content-Type"))
		answer, err := http.DefaultClient.Do(request)
		if err != nil {
			return 0, err
		}
		_ = answer.Body.Close()
		return answer.StatusCode, nil
	}

	status, err := put(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, status)
	requireEmptyTemp(t)

	// The client disconnects inside the uploaded file, before the manifest arrives.
	broken := io.MultiReader(bytes.NewReader(raw[:len(raw)/4]), brokenReader{})
	_, err = put(broken)
	require.Error(t, err)
	requireEmptyTemp(t)

	active.Store(full)
	status, err = put(bytes.NewReader(raw))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, raw, <-received)
	requireEmptyTemp(t)

	previous := maxProxiedWorkspaceBytes
	maxProxiedWorkspaceBytes = int64(len(raw)) / 2
	defer func() { maxProxiedWorkspaceBytes = previous }()
	limited, _ := newProxyVolumeWorkspaceContext(t, []volume.WorkspaceFileChange{{Operation: volume.FileOpRename}}, true)
	_, err = proxiedVolumeWorkspacePermissionsInternal(limited.Request())
	var tooLarge *http.MaxBytesError
	require.ErrorAs(t, err, &tooLarge)
}

func TestForwardedVolumeFilesHaveNoNameWhileTheyAreRead(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	c, raw := newProxyVolumeWorkspaceContext(t, []volume.WorkspaceFileChange{{Operation: volume.FileOpRename}}, true)
	_, err := proxiedVolumeWorkspacePermissionsInternal(c.Request())
	require.NoError(t, err)
	requireEmptyTemp(t) // The Edge tunnel reads the body later; a crash until then leaves no file.
	replayed, err := io.ReadAll(c.Request().Body)
	require.NoError(t, err)
	require.Equal(t, raw, replayed)
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
