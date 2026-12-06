// Source: getarcaneapp/arcane/backend/frontend/frontend_test.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: ; functional cut: removed Svelte-specific metadata or asset paths. #792: file system parameter for tests.

//go:build !exclude_frontend

package frontend

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
)

// TestRegisterFrontend_ServesSPA checks client routes, missing assets and API routes.
func TestRegisterFrontend_ServesSPA(t *testing.T) {
	e := echo.New()
	e.GET("/api/health", func(c *echo.Context) error {
		return c.String(http.StatusOK, "ok")
	})
	require.NoError(t, RegisterFrontend(e))

	for _, path := range []string{"/", "/containers/some-id"} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		require.Equal(t, http.StatusOK, rec.Code, "path %s", path)
		require.Contains(t, rec.Body.String(), "<!doctype html", "path %s should serve index.html", path)
	}

	missingChunk := httptest.NewRecorder()
	e.ServeHTTP(missingChunk, httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil))
	require.Equal(t, http.StatusNotFound, missingChunk.Code)
	require.NotContains(t, missingChunk.Body.String(), "<!doctype html")

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.True(t, strings.HasPrefix(rec.Body.String(), "ok"))
}

// TestRegisterFrontend_ServesInstallFiles checks that the manifest and icons are
// served without a session, with their own content type and cache policy.
func TestRegisterFrontend_ServesInstallFiles(t *testing.T) {
	manifest := `{"name":"Docklet Next","start_url":"/","scope":"/","display":"standalone"}`
	png := "\x89PNG\r\n\x1a\n" + strings.Repeat("\x00", 32)
	e := echo.New()
	require.NoError(t, registerFrontendFS(e, fstest.MapFS{
		"index.html":      {Data: []byte("<!doctype html><title>Docklet Next</title>")},
		"app.webmanifest": {Data: []byte(manifest)},
		"icon-192.png":    {Data: []byte(png)},
		"assets/index.js": {Data: []byte("export {}")},
	}))

	cases := []struct{ path, contentType, cache, body string }{
		{"/app.webmanifest", "application/manifest+json", "no-cache, no-store, must-revalidate", manifest},
		{"/icon-192.png", "image/png", "public, max-age=86400", png},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		// No cookie or authorization header: the browser fetches these before and without sign-in.
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		require.Equal(t, http.StatusOK, rec.Code, tc.path)
		require.True(t, strings.HasPrefix(rec.Header().Get("Content-Type"), tc.contentType), "%s: %s", tc.path, rec.Header().Get("Content-Type"))
		require.Equal(t, tc.cache, rec.Header().Get("Cache-Control"), tc.path)
		require.Equal(t, tc.body, rec.Body.String(), tc.path)
	}
}
