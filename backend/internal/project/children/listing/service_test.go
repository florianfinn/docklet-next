// Source: getarcaneapp/arcane/backend/internal/project/children/listing/service_test.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; functional cut: removed S3 backup destinations.

package listing

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/docker/compose/v5/pkg/api"
	"github.com/florianfinn/docklet-next/types/project"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.getarcane.app/updater/labels"

	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/iconcatalog"
)

func TestCalculateProjectStatus(t *testing.T) {
	tests := []struct {
		name     string
		services []project.RuntimeService
		want     string
	}{
		{
			name:     "empty",
			services: []project.RuntimeService{},
			want:     project.StatusUnknown,
		},
		{
			name: "all running",
			services: []project.RuntimeService{
				{Status: "running"},
				{Status: "up"},
			},
			want: project.StatusRunning,
		},
		{
			name: "all stopped",
			services: []project.RuntimeService{
				{Status: "exited"},
				{Status: "stopped"},
			},
			want: project.StatusStopped,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ProjectStatus(tt.services)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestProjectStatusFromContainerSummaries(t *testing.T) {
	running := container.Summary{State: container.StateRunning, Status: "Up 3 minutes"}
	created := container.Summary{State: container.StateCreated, Status: "Created"}
	failed := container.Summary{State: container.StateExited, Status: "Exited (1) 2 minutes ago"}
	finished := container.Summary{State: container.StateExited, Status: "Exited (0) 2 minutes ago"}
	terminated := container.Summary{State: container.StateExited, Status: "Exited (143) 2 minutes ago"}
	killed := container.Summary{State: container.StateExited, Status: "Exited (137) 2 minutes ago"}
	dead := container.Summary{State: container.StateDead, Status: "Dead"}
	unresolved := container.Summary{State: container.StateExited}
	tests := []struct {
		name       string
		containers []container.Summary
		want       string
	}{
		{"running with created", []container.Summary{running, created}, project.StatusPartiallyRunning},
		{"running with failed exit", []container.Summary{running, failed}, project.StatusPartiallyRunning},
		{"running with successful exit", []container.Summary{running, finished}, project.StatusRunning},
		{"running with clean SIGTERM stop", []container.Summary{running, terminated}, project.StatusRunning},
		{"running with killed exit", []container.Summary{running, killed}, project.StatusPartiallyRunning},
		{"all exited successfully", []container.Summary{finished, finished}, project.StatusStopped},
		{"all created", []container.Summary{created}, project.StatusStopped},
		{"running with dead", []container.Summary{running, dead}, project.StatusPartiallyRunning},
		{"running with unknown exit code", []container.Summary{running, unresolved}, project.StatusRunning},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var services []project.RuntimeService
			for _, c := range tt.containers {
				services = append(services, RuntimeServiceFromContainer(iconcatalog.DefaultCatalog, c, projects.ArcaneComposeMetadata{}, "", nil))
			}
			assert.Equal(t, tt.want, ProjectStatus(services))
		})
	}
}

func TestStatusCounts_FallsBackToStoredStatus(t *testing.T) {
	svc := New(func(context.Context) ([]container.Summary, error) { return nil, errors.New("docker unavailable") }, nil, nil)

	counts := svc.StatusCounts(t.Context(), []project.Record{
		{Status: project.StatusRunning},
		{Status: project.StatusStopped},
		{Status: project.StatusUnknown},
		{Status: project.StatusRunning, IsArchived: true},
	})

	assert.Equal(t, project.StatusCounts{TotalProjects: 4, ArchivedProjects: 1, RunningProjects: 1, StoppedProjects: 1}, counts)
}

func TestMapProjectToDto_SetsRedeployDisabledFromRuntimeServices(t *testing.T) {
	projectPath := filepath.Join(t.TempDir(), "arcane")
	now := time.Now()
	proj := project.Record{
		Name:         "arcane-directory",
		Path:         projectPath,
		ServiceCount: 1,
		ID:           "project-arcane",
		CreatedAt:    now,
		UpdatedAt:    &now,
	}

	tests := []struct {
		name               string
		containerID        string
		currentContainerID string
		currentErr         error
		labels             map[string]string
		wantProject        bool
		wantService        bool
	}{
		{
			name:               "current Arcane server container disables project redeploy",
			containerID:        "arcane1234567890",
			currentContainerID: "arcane1234567890",
			labels: map[string]string{
				"com.docker.compose.project": "arcane",
				"com.docker.compose.service": "server",
				labels.LabelArcane:           "true",
			},
			wantProject: true,
			wantService: true,
		},
		{
			name:               "current legacy Arcane server container disables project redeploy",
			containerID:        "arcane1234567890",
			currentContainerID: "arcane1234567890",
			labels: map[string]string{
				"com.docker.compose.project":   "arcane",
				"com.docker.compose.service":   "server",
				labels.LabelArcaneLegacyServer: "true",
			},
			wantProject: true,
			wantService: true,
		},
		{
			name:        "Arcane server container fails closed when current container is unavailable",
			containerID: "arcane1234567890",
			currentErr:  errors.New("not running in docker"),
			labels: map[string]string{
				"com.docker.compose.project": "arcane",
				"com.docker.compose.service": "server",
				labels.LabelArcane:           "true",
			},
			wantProject: true,
			wantService: true,
		},
		{
			name:               "current Arcane agent container disables project redeploy",
			containerID:        "agent1234567890",
			currentContainerID: "agent1234567890",
			labels: map[string]string{
				"com.docker.compose.project": "arcane",
				"com.docker.compose.service": "agent",
				labels.LabelArcane:           "true",
				labels.LabelArcaneAgent:      "true",
			},
			wantProject: true,
			wantService: true,
		},
		{
			name:               "non Arcane container stays redeployable",
			containerID:        "regular1234567890",
			currentContainerID: "regular1234567890",
			labels: map[string]string{
				"com.docker.compose.project": "arcane",
				"com.docker.compose.service": "postgres",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.labels[api.WorkingDirLabel] = projectPath
			details := row(filepath.Dir(projectPath), iconcatalog.DefaultCatalog, proj, Snapshot{byProject: map[string][]container.Summary{
				"arcane": {
					{
						ID:     tt.containerID,
						Image:  "ghcr.io/getarcaneapp/arcane:latest",
						State:  "running",
						Status: "Up",
						Names:  []string{"/arcane-server"},
						Labels: tt.labels,
					},
					{
						ID: "unrelated-container",
						Labels: map[string]string{
							api.ProjectLabel:    "arcane",
							api.WorkingDirLabel: filepath.Join(filepath.Dir(projectPath), "unrelated"),
							api.ServiceLabel:    "other",
						},
					},
				},
			}, currentContainerID: tt.currentContainerID, currentContainerErr: tt.currentErr})

			require.Equal(t, tt.wantProject, details.RedeployDisabled)
			require.Len(t, details.RuntimeServices, 1)
			require.Equal(t, tt.containerID, details.RuntimeServices[0].ContainerID)
			require.Equal(t, tt.wantService, details.RuntimeServices[0].RedeployDisabled)
		})
	}
}

func TestProjectListRow_SeedsHasBuildDirectiveFromPersistedRefs(t *testing.T) {
	projectsDirectory := t.TempDir()

	now := time.Now()
	tests := []struct {
		name               string
		buildImageRefsJSON *string
		want               bool
	}{
		{name: "build refs persisted", buildImageRefsJSON: new(`["demo-worker"]`), want: true},
		{name: "no build services", buildImageRefsJSON: new(`[]`), want: false},
		{name: "refs never resolved", buildImageRefsJSON: nil, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := project.Record{ID: tt.name, Name: tt.name, Path: t.TempDir(), UpdatedAt: &now, BuildImageRefsJSON: tt.buildImageRefsJSON}
			assert.Equal(t, tt.want, row(projectsDirectory, iconcatalog.DefaultCatalog, p, Snapshot{}).HasBuildDirective)
		})
	}
}

func TestServiceCounts(t *testing.T) {
	tests := []struct {
		name        string
		services    []project.RuntimeService
		wantTotal   int
		wantRunning int
	}{
		{
			name: "mixed status",
			services: []project.RuntimeService{
				{Name: "s1", Status: "running"},
				{Name: "s2", Status: "exited"},
				{Name: "storage", Status: "up"},
			},
			wantTotal:   3,
			wantRunning: 2,
		},
		{
			name: "all stopped",
			services: []project.RuntimeService{
				{Name: "s1", Status: "exited"},
			},
			wantTotal:   1,
			wantRunning: 0,
		},
		{
			name:        "empty",
			services:    []project.RuntimeService{},
			wantTotal:   0,
			wantRunning: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			total, running := ServiceCounts(tt.services)
			assert.Equal(t, tt.wantTotal, total)
			assert.Equal(t, tt.wantRunning, running)
		})
	}
}
