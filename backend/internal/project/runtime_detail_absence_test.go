// Source: docklet-next/issues/767
// Revision: b656aeaa49f45459966e49b79117c4acbc0fa744
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original coverage: the runtime detail reports not-created only for confirmed container absence.

package project

import (
	"context"
	"encoding/json"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/project/children/listing"
	dto "github.com/florianfinn/docklet-next/types/project"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
)

// absenceDockerServer answers container lists with the containers matching every label filter, as
// the daemon does, so a list scoped to one Compose name cannot see another name's containers.
// failGlobal fails only the unscoped Compose list (label key without value). A container labelled
// example.hidden-from-ps appears only in the unscoped list, as one created between both reads would.
func absenceDockerServer(t *testing.T, containers []container.Summary, exitCodes map[string]int, failScoped, failGlobal bool) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			_, _ = w.Write([]byte("OK"))
		case strings.HasSuffix(r.URL.Path, "/version"):
			_ = json.NewEncoder(w).Encode(map[string]string{"ApiVersion": "1.41", "MinAPIVersion": "1.24", "Version": "24.0.0"})
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			var filters map[string]map[string]bool
			if raw := r.URL.Query().Get("filters"); raw != "" {
				require.NoError(t, json.Unmarshal([]byte(raw), &filters))
			}
			scoped := false
			for label := range filters["label"] {
				scoped = scoped || strings.HasPrefix(label, "com.docker.compose.project=")
			}
			if (scoped && failScoped) || (!scoped && failGlobal) {
				http.Error(w, "daemon unavailable", http.StatusInternalServerError)
				return
			}
			matched := []container.Summary{}
			for _, c := range containers {
				ok := !scoped || c.Labels["example.hidden-from-ps"] == ""
				for label := range filters["label"] {
					key, value, hasValue := strings.Cut(label, "=")
					actual, present := c.Labels[key]
					ok = ok && present && (!hasValue || actual == value)
				}
				if ok {
					matched = append(matched, c)
				}
			}
			_ = json.NewEncoder(w).Encode(matched)
		case strings.Contains(r.URL.Path, "/containers/") && strings.HasSuffix(r.URL.Path, "/json"):
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/containers/")+len("/containers/") : len(r.URL.Path)-len("/json")]
			for _, c := range containers {
				if c.ID == id {
					_ = json.NewEncoder(w).Encode(container.InspectResponse{ID: c.ID, State: &container.State{Status: c.State, Running: c.State == container.StateRunning, ExitCode: exitCodes[c.ID]}, Config: &container.Config{Labels: c.Labels}})
					return
				}
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(func() { server.CloseClientConnections(); server.Close() })
	return server
}

func composeContainer(id, project, service, workingDir string, state container.ContainerState) container.Summary {
	return container.Summary{ID: id, Names: []string{"/" + project + "-" + service + "-1"}, State: state, Status: string(state), Image: "registry.example.com/" + service + ":1",
		Labels: map[string]string{"com.docker.compose.project": project, "com.docker.compose.service": service, "com.docker.compose.project.working_dir": workingDir, "com.docker.compose.oneoff": "False", "com.docker.compose.config-hash": "example-hash"}}
}

type absenceCase struct {
	compose    string
	rename     string // compose name written after the stored name was observed
	containers func(path string) []container.Summary
	exitCodes  map[string]int
	failScoped bool
	failGlobal bool
	want       map[string]string
	status     string
}

func runAbsenceCase(t *testing.T, c absenceCase) dto.Details {
	t.Helper()
	svc, root := runtimeIdentityFixture(t)
	row := runtimeIdentityProject(t, svc, root, "example-project", "alpha", c.compose)
	svc.refreshComposeProjectName(t.Context(), row)
	if c.rename != "" {
		require.NoError(t, os.WriteFile(filepath.Join(row.Path, "compose.yaml"), []byte("name: "+c.rename+"\n"+c.compose), 0600))
	}
	var containers []container.Summary
	if c.containers != nil {
		containers = c.containers(row.Path)
	}
	server := absenceDockerServer(t, containers, c.exitCodes, c.failScoped, c.failGlobal)
	t.Setenv("DOCKER_HOST", dockerHostFromProjectRuntimeServerURL(t, server.URL))
	svc.dockerService = &docker.DockerClientService{Client: newTestDockerClient(t, server)}
	svc.initChildren(nil, nil)
	svc.listing = listing.New(func(context.Context) ([]container.Summary, error) { return containers, nil }, nil, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	detail, err := svc.GetProjectDetails(ctx, row.ID, dto.DetailsOptions{IncludeRuntimeServices: true})
	require.NoError(t, err)
	// Assert the serialized DTO, as the assigned-user /runtime read sends it.
	body, err := json.Marshal(detail)
	require.NoError(t, err)
	var wire struct {
		Status          string `json:"status"`
		RuntimeServices []struct {
			Name        string `json:"name"`
			Status      string `json:"status"`
			ContainerID string `json:"containerId"`
		} `json:"runtimeServices"`
	}
	require.NoError(t, json.Unmarshal(body, &wire))
	got := map[string]string{}
	for _, s := range wire.RuntimeServices {
		got[s.Name] = s.Status
		if s.Status == dto.ServiceNotCreated {
			require.Empty(t, s.ContainerID)
		}
	}
	require.Equal(t, c.want, got)
	if c.status != "" {
		require.Equal(t, c.status, wire.Status)
	}
	return detail
}

const absenceTwoServices = "services:\n  app:\n    image: registry.example.com/app:1\n  db:\n    image: registry.example.com/db:1\n"

func TestRuntimeDetailConfirmedAbsence(t *testing.T) {
	t.Run("down removed every container", func(t *testing.T) {
		runAbsenceCase(t, absenceCase{compose: absenceTwoServices, want: map[string]string{"app": "not-created", "db": "not-created"}, status: dto.StatusStopped})
	})
	t.Run("build-only service never deployed", func(t *testing.T) {
		detail := runAbsenceCase(t, absenceCase{compose: "services:\n  app:\n    build: ./app\n", want: map[string]string{"app": "not-created"}, status: dto.StatusStopped})
		require.Empty(t, detail.RuntimeServices[0].Image)
	})
	t.Run("one service running, one removed", func(t *testing.T) {
		runAbsenceCase(t, absenceCase{compose: absenceTwoServices,
			containers: func(path string) []container.Summary {
				return []container.Summary{composeContainer("c-app", "alpha", "app", path, container.StateRunning)}
			},
			want: map[string]string{"app": "running", "db": "not-created"}, status: dto.StatusPartiallyRunning})
	})
	t.Run("name changed while the old name still runs the service", func(t *testing.T) {
		runAbsenceCase(t, absenceCase{compose: absenceTwoServices, rename: "manual_p",
			containers: func(path string) []container.Summary {
				return []container.Summary{composeContainer("c-old", "alpha", "app", "/srv/elsewhere", container.StateRunning)}
			},
			want: map[string]string{"app": "stopped", "db": "not-created"}})
	})
	t.Run("name changed and the stack directory still runs the service under another name", func(t *testing.T) {
		runAbsenceCase(t, absenceCase{compose: absenceTwoServices, rename: "manual_p",
			containers: func(path string) []container.Summary {
				return []container.Summary{composeContainer("c-alias", "legacy_name", "app", path, container.StateExited)}
			},
			want: map[string]string{"app": "stopped", "db": "not-created"}})
	})
	t.Run("name changed and no container under either name", func(t *testing.T) {
		runAbsenceCase(t, absenceCase{compose: absenceTwoServices, rename: "manual_p", want: map[string]string{"app": "not-created", "db": "not-created"}})
	})
	t.Run("compose ps fails", func(t *testing.T) {
		runAbsenceCase(t, absenceCase{compose: absenceTwoServices, failScoped: true, failGlobal: true, want: map[string]string{"app": "stopped", "db": "stopped"}})
	})
	t.Run("absence list fails after ps", func(t *testing.T) {
		runAbsenceCase(t, absenceCase{compose: absenceTwoServices, failGlobal: true,
			containers: func(path string) []container.Summary {
				return []container.Summary{composeContainer("c-app", "alpha", "app", path, container.StateRunning)}
			},
			want: map[string]string{"app": "running", "db": "stopped"}})
	})
	t.Run("container appears only in the absence list", func(t *testing.T) {
		runAbsenceCase(t, absenceCase{compose: absenceTwoServices,
			containers: func(path string) []container.Summary {
				late := composeContainer("c-late", "alpha", "db", path, container.StateCreated)
				late.Labels["example.hidden-from-ps"] = "true"
				return []container.Summary{composeContainer("c-app", "alpha", "app", path, container.StateRunning), late}
			},
			want: map[string]string{"app": "running", "db": "stopped"}})
	})
}

func TestRuntimeDetailExitStatus(t *testing.T) {
	for _, tt := range []struct {
		name string
		code int
		want string
	}{
		{"successful exit", 0, dto.StatusRunning},
		{"failed exit", 1, dto.StatusPartiallyRunning},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runAbsenceCase(t, absenceCase{
				compose: absenceTwoServices,
				containers: func(path string) []container.Summary {
					return []container.Summary{
						composeContainer("c-app", "alpha", "app", path, container.StateRunning),
						composeContainer("c-db", "alpha", "db", path, container.StateExited),
					}
				},
				exitCodes: map[string]int{"c-db": tt.code},
				want:      map[string]string{"app": "running", "db": "exited"},
				status:    tt.want,
			})
		})
	}
}

func TestProjectStatusCountsRemovedServicesAsStopped(t *testing.T) {
	removed := []dto.RuntimeService{{Name: "app", Status: dto.ServiceNotCreated}, {Name: "db", Status: dto.ServiceNotCreated}}
	require.Equal(t, dto.StatusStopped, listing.ProjectStatus(removed))
	require.Equal(t, dto.StatusPartiallyRunning, listing.ProjectStatus([]dto.RuntimeService{{Name: "app", Status: "running"}, {Name: "db", Status: dto.ServiceNotCreated}}))
}

// The web fixture carries the hub's own /runtime detail bytes for a stack removed by `down` and for a
// renamed stack whose old name still runs one service. UPDATE_WEB_FIXTURES=1 regenerates it.
func TestRuntimeDetailAbsenceWebFixture(t *testing.T) {
	removed := runAbsenceCase(t, absenceCase{compose: absenceTwoServices, want: map[string]string{"app": "not-created", "db": "not-created"}})
	retained := runAbsenceCase(t, absenceCase{compose: absenceTwoServices, rename: "manual_p",
		containers: func(path string) []container.Summary {
			return []container.Summary{composeContainer("c-old", "alpha", "app", "/srv/elsewhere", container.StateRunning)}
		},
		want: map[string]string{"app": "stopped", "db": "not-created"}})
	for _, detail := range []*dto.Details{&removed, &retained} {
		detail.CreatedAt, detail.UpdatedAt, detail.Path = "", "", "/srv/projects/"+detail.Name
		// Services without a container follow the definition's map order.
		slices.SortFunc(detail.RuntimeServices, func(a, b dto.RuntimeService) int { return strings.Compare(a.Name, b.Name) })
	}
	body, err := jsonv2.Marshal(struct {
		Removed  dto.Details `json:"removed"`
		Retained dto.Details `json:"retained"`
	}{removed, retained}, jsonv1.FormatDurationAsNano(true), jsonv2.Deterministic(true), jsontext.WithIndent("  "))
	require.NoError(t, err)
	body = append(body, '\n')
	path := "../../../web/src/data/http/testdata/runtime-detail-absence.json"
	if os.Getenv("UPDATE_WEB_FIXTURES") == "1" {
		require.NoError(t, os.WriteFile(path, body, 0644))
	}
	expected, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(expected), string(body), "web fixture differs from producer bytes; regenerate with UPDATE_WEB_FIXTURES=1")
}
