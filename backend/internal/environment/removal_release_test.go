// Source: docklet-next/issues/885
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 host removal that releases unsettled runs (W4).

package environment

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	dto "github.com/florianfinn/docklet-next/types/environment"
	usertypes "github.com/florianfinn/docklet-next/types/user"
	"github.com/florianfinn/docklet-next/types/version"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// The DELETE body reaches the runtime removal hook verbatim; the typed refusal
// reaches the client with every listed run, and nothing is removed.
func TestDeleteEnvironmentReleaseBodyAndTypedRefusal(t *testing.T) {
	f := newAgentFixture(t, "direct", version.Info{})
	var got [][]string
	blocked := &dto.EnvironmentRemovalBlocked{Code: dto.CodeEnvironmentRunsUnsettled, Status: 409, Runs: []dto.EnvironmentRemovalRun{{RunID: "4f0228d5-65cd-45e9-86b7-225a077c5402", Type: "project.deploy", Target: "Example stack", State: "outcome-unknown", Releasable: true}}}
	f.service.SetRuntimeRemoval(func(_ context.Context, _ string, release []string, remove func(*gorm.DB) error) error {
		got = append(got, release)
		if len(release) == 0 {
			return blocked
		}
		return f.service.db.Transaction(remove)
	})
	mux := http.NewServeMux()
	api := humago.New(mux, huma.DefaultConfig("Removal", "0.0.0"))
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		withUser := context.WithValue(ctx.Context(), usertypes.CurrentUserContextKey{}, &usertypes.Actor{ID: "operator", Username: "operator"})
		next(huma.WithContext(ctx, context.WithValue(withUser, middleware.ContextKeyUserPermissions, authz.SudoPermissionSet())))
	})
	RegisterEnvironments(api, &EnvironmentHandler{environmentService: f.service})
	send := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("DELETE", "/environments/"+f.id, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	refused := send("")
	require.Equal(t, 409, refused.Code, refused.Body.String())
	var problem dto.EnvironmentRemovalBlocked
	require.NoError(t, json.Unmarshal(refused.Body.Bytes(), &problem))
	require.Equal(t, *blocked, problem)
	_, err := f.service.GetEnvironmentByID(t.Context(), f.id)
	require.NoError(t, err, "the refused host stays registered")

	unacknowledged := send(`{"releaseRuns":{"runIds":["4f0228d5-65cd-45e9-86b7-225a077c5402"],"acknowledged":false}}`)
	require.Equal(t, 400, unacknowledged.Code, unacknowledged.Body.String())
	require.Len(t, got, 1, "an unacknowledged release never reaches the runtime")

	confirmed := send(`{"releaseRuns":{"runIds":["4f0228d5-65cd-45e9-86b7-225a077c5402"],"acknowledged":true}}`)
	require.Equal(t, 200, confirmed.Code, confirmed.Body.String())
	require.Equal(t, [][]string{nil, {"4f0228d5-65cd-45e9-86b7-225a077c5402"}}, got)

	op := api.OpenAPI().Paths["/environments/{id}"].Delete
	require.NotNil(t, op.RequestBody)
	require.False(t, op.RequestBody.Required)
	schema := op.Responses["409"].Content["application/problem+json"].Schema
	refs := []string{}
	for _, s := range schema.AnyOf {
		refs = append(refs, s.Ref)
	}
	require.Contains(t, refs, "#/components/schemas/EnvironmentRemovalBlocked")
}
