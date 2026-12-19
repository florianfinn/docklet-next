// Source: docklet-next/issues/533
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 unreadable lifecycle detail over the real Direct and Edge transport.

package activity_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/project"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

type unreadableLifecycleProjects struct {
	*project.ProjectService
	code       string
	unreadable imageDTO.Unreadable
}

func (p *unreadableLifecycleProjects) PrepareImageLifecycle(context.Context, string, string, dto.LifecycleRequest) (*dto.LifecycleIntent, error) {
	problem := imageDTO.Failure(p.code, 409)
	problem.Problem.Message = "synthetic-private agent diagnostic"
	problem.Problem.Unreadable = &p.unreadable
	return nil, problem
}

// BE1.4: the hub keeps a safe unreadable detail only for update.snapshot-unavailable,
// drops an unsafe file, and an agent answers a hub below contract 35 without it.
func TestRuntimeUnreadableDetailDirectEdge(t *testing.T) {
	for _, isEdge := range []bool{false, true} {
		for _, tc := range []struct {
			name, code string
			hub        int
			sent       imageDTO.Unreadable
			want       *imageDTO.Unreadable
		}{
			{"safe", "update.snapshot-unavailable", 35, imageDTO.Unreadable{Kind: "beside-stack", File: "shared.env"}, &imageDTO.Unreadable{Kind: "beside-stack", File: "shared.env"}},
			{"host path", "update.snapshot-unavailable", 35, imageDTO.Unreadable{Kind: "recorded-input", File: "/srv/private/app.env"}, &imageDTO.Unreadable{Kind: "recorded-input"}},
			{"unknown kind", "update.snapshot-unavailable", 35, imageDTO.Unreadable{Kind: "arbitrary", File: "shared.env"}, nil},
			{"other code", "update.target-changed", 35, imageDTO.Unreadable{Kind: "beside-stack", File: "shared.env"}, nil},
			{"hub 34", "update.snapshot-unavailable", 34, imageDTO.Unreadable{Kind: "beside-stack", File: "shared.env"}, nil},
		} {
			t.Run(map[bool]string{false: "direct", true: "edge"}[isEdge]+"/"+tc.name, func(t *testing.T) {
				f := newRemoteIntegration(t, isEdge, func(agent *runtimeServicesFixture) {
					agent.adapter = activity.NewRuntimeServiceAdapter(&unreadableLifecycleProjects{ProjectService: agent.projects, code: tc.code, unreadable: tc.sent}, agent.containers)
				})
				if tc.hub < imageDTO.UnreadableContractVersion {
					f.handlerMu.Lock()
					original := f.receiverHandler
					f.receiverHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						r.Header.Set(activityDTO.RuntimeHubContractHeader, strconv.Itoa(tc.hub))
						original.ServeHTTP(w, r)
					})
					f.handlerMu.Unlock()
				}
				target := activity.RuntimeTarget{Kind: "stack", ID: "example-project"}
				f.agent.project(target.ID, target.ID, "services:\n  app:\n    image: registry.example.com/app:1\n")
				_, err := f.sender.Resolve(t.Context(), activityDTO.RuntimeTargetRequest{Registration: activityDTO.RuntimeExecutorIdentity{ManagerID: f.store.ManagerID, RegistrationID: f.store.RegistrationID, ExecutorGeneration: f.store.ExecutorGeneration}, Target: target, Lifecycle: &dto.LifecycleRequest{ExpectedRevision: "example-revision"}})
				var problem *imageDTO.OperationError
				require.ErrorAs(t, err, &problem)
				require.Equal(t, tc.code, problem.Problem.Code)
				require.Equal(t, tc.want, problem.Problem.Unreadable)
				require.NotContains(t, problem.Problem.Message, "private")
			})
		}
	}
}
