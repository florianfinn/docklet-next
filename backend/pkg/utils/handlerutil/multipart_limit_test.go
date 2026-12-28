// Source: docklet-next/docs/design/request-limits.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original proofs for the multipart limit and its temporary files over a real HTTP server.

package handlerutil

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
)

type uploadInput struct {
	RawBody multipart.Form `contentType:"multipart/form-data"`
}

func multipartServer(t *testing.T, limit int64, seen *int64) *httptest.Server {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	e := echo.New()
	type key struct{}
	// The production chain replaces the request several times in the same way.
	replace := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			c.SetRequest(c.Request().WithContext(context.WithValue(c.Request().Context(), key{}, 1)))
			return next(c)
		}
	}
	group := e.Group("/api", replace, replace)
	api := humaecho.NewWithGroup(e, group, huma.DefaultConfig("test", "1"))
	op := huma.Operation{OperationID: "upload", Method: http.MethodPost, Path: "/upload"}
	huma.Register(api, BoundMultipart(api, op, func(context.Context) int64 { return limit }), func(_ context.Context, input *uploadInput) (*struct{}, error) {
		*seen = input.RawBody.File["file"][0].Size
		return nil, nil
	})
	server := httptest.NewServer(e)
	t.Cleanup(server.Close)
	return server
}

func postFile(t *testing.T, url string, size int, chunked bool) int {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "a.bin")
	require.NoError(t, err)
	_, err = part.Write(make([]byte, size))
	require.NoError(t, err)
	require.NoError(t, form.Close())
	var reader io.Reader = &body
	if chunked {
		reader = io.MultiReader(&body)
	}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url+"/api/upload", reader)
	require.NoError(t, err)
	request.Header.Set("Content-Type", form.FormDataContentType())
	answer, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer answer.Body.Close()
	return answer.StatusCode
}

func requireNoTempFiles(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool {
		entries, err := os.ReadDir(os.TempDir())
		return err == nil && len(entries) == 0
	}, 5*time.Second, 10*time.Millisecond, "multipart files stayed on disk")
}

func TestBoundMultipartRemovesTemporaryFiles(t *testing.T) {
	var seen int64
	server := multipartServer(t, 4<<20, &seen)
	require.Equal(t, http.StatusNoContent, postFile(t, server.URL, 2<<20, false))
	require.EqualValues(t, 2<<20, seen)
	requireNoTempFiles(t)
}

func TestBoundMultipartRefusesOversizedRequests(t *testing.T) {
	var seen int64
	server := multipartServer(t, 1<<20, &seen)
	require.Equal(t, http.StatusRequestEntityTooLarge, postFile(t, server.URL, 2<<20, false))
	require.GreaterOrEqual(t, postFile(t, server.URL, 2<<20, true), 400, "a request without a length")
	require.Zero(t, seen)
	requireNoTempFiles(t)
}

func TestWorkspaceUploadLimitGrowsWithTheFileLimit(t *testing.T) {
	require.EqualValues(t, 201<<20, WorkspaceUploadLimit(10<<20))
	require.EqualValues(t, 1025<<20, WorkspaceUploadLimit(200<<20))
	require.EqualValues(t, 2049<<20, WorkspaceUploadLimit(2048<<20), "one allowed file always fits")
}
