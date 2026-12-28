// Source: docklet-next/docs/design/request-limits.md
// Revision: 683ece788490b825ad2bbbedb2245e5ea25a1fa7
// Retrieved: 2026-12-26
// License: Apache-2.0
// Deviations: Original guard that every operation with a request body states a size limit.

package api

import (
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/pkg/utils/handlerutil"
)

// Huma sets a default limit for typed bodies only. Raw and multipart bodies are unlimited unless the
// operation sets MaxBodyBytes or goes through handlerutil.BoundMultipart.
func TestEveryRequestBodyHasALimit(t *testing.T) {
	bodies := 0
	for path, item := range SetupAPIForSpec().OpenAPI().Paths {
		for _, op := range []*huma.Operation{item.Get, item.Post, item.Put, item.Patch, item.Delete} {
			if op == nil || op.RequestBody == nil {
				continue
			}
			bodies++
			if op.RequestBody.Content["multipart/form-data"] != nil {
				require.Equal(t, true, op.Metadata[handlerutil.MetaMultipartBounded], "%s %s", op.Method, path)
				continue
			}
			require.Positive(t, op.MaxBodyBytes, "%s %s (%s)", op.Method, path, op.OperationID)
		}
	}
	require.Greater(t, bodies, 100)
}
