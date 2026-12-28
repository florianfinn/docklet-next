// Source: docklet-next/docs/design/request-limits.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original request size limit and temporary file cleanup for multipart operations.

package handlerutil

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
)

const (
	multipartOverheadBytes  = 1 << 20
	workspaceUploadFiles    = 20
	maxWorkspaceUploadBytes = 1 << 30
)

// WorkspaceUploadLimit is the total request size for a workspace whose files may each have fileBytes.
func WorkspaceUploadLimit(fileBytes int64) int64 {
	return max(fileBytes, min(fileBytes*workspaceUploadFiles, maxWorkspaceUploadBytes)) + multipartOverheadBytes
}

// SingleUploadLimit is the total request size for one file of fileBytes.
func SingleUploadLimit(fileBytes int64) int64 { return fileBytes + multipartOverheadBytes }

// BoundMultipart limits the whole request of a multipart operation and removes the temporary files
// of its form. Huma applies MaxBodyBytes to other bodies only, and net/http removes the files only
// through the request it created, which the middleware chain has replaced by then.
func BoundMultipart(api huma.API, op huma.Operation, limit func(context.Context) int64) huma.Operation {
	op.Middlewares = append(huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
		c := humaecho.Unwrap(ctx)
		request, allowed := c.Request(), limit(ctx.Context())
		if request.ContentLength > allowed {
			if err := huma.WriteErr(api, ctx, http.StatusRequestEntityTooLarge, fmt.Sprintf("request body is too large limit=%d bytes", allowed)); err != nil {
				slog.WarnContext(ctx.Context(), "failed to write upload limit response", "error", err)
			}
			return
		}
		request.Body = http.MaxBytesReader(c.Response(), request.Body, allowed)
		defer func() {
			if form := c.Request().MultipartForm; form != nil {
				_ = form.RemoveAll()
			}
		}()
		next(ctx)
	}}, op.Middlewares...)
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata[MetaMultipartBounded] = true
	return op
}

// MetaMultipartBounded marks operations that went through BoundMultipart.
const MetaMultipartBounded = "docklet:multipart-bounded"
