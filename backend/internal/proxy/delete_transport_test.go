// Source: docklet-next/issues/684
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original verified-current Traefik route deletion.

package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/florianfinn/docklet-next/backend/internal/environment"
	"github.com/florianfinn/docklet-next/backend/internal/middleware"
	"github.com/florianfinn/docklet-next/backend/pkg/authz"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/edge"
	"github.com/florianfinn/docklet-next/types/contract"
	dto "github.com/florianfinn/docklet-next/types/proxy"
	"github.com/florianfinn/docklet-next/types/version"
	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
)

func TestTraefikAbsentNewSideDirectEdge(t *testing.T) {
	for _, mode := range []string{"direct", "edge"} {
		t.Run(mode, func(t *testing.T) {
			x := newFixture(t)
			x.a.Gate = x.mods
			x.request.Instance.Authority = dto.FileAuthority
			require.NoError(t, x.db.Exec("INSERT INTO api_keys(id,name,key_hash,key_prefix,kind) VALUES(?,?,?,?,?)", "example", "Example key", "example", "example", "environment").Error)
			x.request.Change.Kind = "delete-route"
			x.e.new = Snapshot(nil, false)
			old := x.f.files[x.request.Target]
			require.NoError(t, x.db.Create(&verifiedFile{Source: "host\x00" + x.request.Instance.Source.Canonical, Path: x.request.Target, Hash: old.Hash, Content: old.Content}).Error)
			admin := true
			routerFor := func(m *Module, agent bool) *echo.Echo {
				router := echo.New()
				api := humaecho.NewWithGroup(router, router.Group("/api"), huma.DefaultConfig("certificate", "test"))
				api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
					next(huma.WithContext(ctx, context.WithValue(ctx.Context(), middleware.ContextKeyUserPermissions, &authz.PermissionSet{Sudo: admin})))
				})
				m.RegisterRoutes(api, agent)
				return router
			}
			host := routerFor(&Module{Agent: x.a, Settings: x.settings, Modules: x.mods}, true)
			serve := func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/app-version" {
					w.Header().Set("Content-Type", "application/json")
					require.NoError(t, json.NewEncoder(w).Encode(version.Info{AgentContractVersion: contract.AgentHubVersion, AgentContractFingerprint: contract.AgentHubFingerprint}))
					return
				}
				if r.URL.Path == "/api/environments/0/system/health" {
					w.WriteHeader(200)
					return
				}
				host.ServeHTTP(w, r)
			}
			server := httptest.NewServer(http.HandlerFunc(serve))
			defer server.Close()
			env := x.request.Instance.EnvironmentID
			endpoint := server.URL
			token := "example"
			if mode == "edge" {
				endpoint = "edge://example"
				conn := &contractConn{}
				tunnel := edge.NewAgentTunnelWithConn(env, conn)
				tunnel.APIKeyID = "example"
				tunnel.TokenHash = edge.AgentTokenHash(token)
				tunnel.Capabilities = edge.AdvertisedEdgeCommands()
				conn.send = func(message *edge.TunnelMessage) {
					if message.Type != edge.MessageTypeCommandRequest {
						return
					}
					request := httptest.NewRequest(message.Method, message.Path, bytes.NewReader(message.Body))
					request.Header.Set("Content-Type", "application/json")
					response := httptest.NewRecorder()
					serve(response, request)
					pending, ok := tunnel.Pending.Load(message.ID)
					require.True(t, ok)
					pending.(*edge.PendingRequest).ResponseCh <- &edge.TunnelMessage{ID: message.ID, Type: edge.MessageTypeResponse, Status: response.Code, Body: response.Body.Bytes()}
				}
				edge.GetRegistry().Register(env, tunnel)
				defer edge.GetRegistry().Unregister(env)
			}
			require.NoError(t, x.db.Create(&environment.Environment{ID: env, ApiUrl: endpoint, Name: "Example", Enabled: true, IsEdge: mode == "edge", Status: "pending", AccessToken: &token, ApiKeyID: new("example")}).Error)
			hosts := environment.NewEnvironmentService(x.db, server.Client(), nil, nil, x.settings, nil)
			tr := &HostTransport{Hosts: hosts}
			op, err := tr.Apply(t.Context(), x.request)
			require.NoError(t, err)
			require.Equal(t, dto.Verified, op.State)
			require.False(t, op.New.Present)
			require.Empty(t, op.New.Hash)
			queried, err := tr.Query(t.Context(), x.query())
			require.NoError(t, err)
			require.Equal(t, op.New, queried.New)
			require.NotContains(t, x.f.files, x.request.Target)
		})
	}
}
