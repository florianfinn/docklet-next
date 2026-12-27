// Source: docklet-next/issues/703
// Revision: 5a6d591d1f6e0dbc2052ff01e8c938cbfa7326bc
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original start-generation stop acknowledgement sample tests.

package history

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/client"
	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/runtimeintent"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	dto "github.com/florianfinn/docklet-next/types/history"
)

// ackDaemon lists the given containers (id → StartedAt, all exited) and runs
// onList once while the list request is served, i.e. after the sample read its
// cleanup candidates and before it inspects.
type ackDaemon struct {
	mu      sync.Mutex
	started map[string]string
	slow    string
	onList  func()
	labels  map[string]map[string]string
}

func (d *ackDaemon) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	d.mu.Lock()
	defer d.mu.Unlock()
	switch {
	case strings.HasSuffix(r.URL.Path, "/_ping"):
		w.WriteHeader(200)
	case strings.HasSuffix(r.URL.Path, "/containers/json"):
		if d.onList != nil {
			d.onList()
			d.onList = nil
		}
		items := []any{}
		for id := range d.started {
			items = append(items, map[string]any{"Id": id, "Names": []string{"/" + id}, "State": "exited"})
		}
		if d.slow != "" {
			items = append(items, map[string]any{"Id": d.slow, "Names": []string{"/" + d.slow}, "State": "exited"})
		}
		_ = json.NewEncoder(w).Encode(items)
	case d.slow != "" && strings.HasSuffix(r.URL.Path, "/"+d.slow+"/json"):
		d.mu.Unlock()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
		d.mu.Lock()
	case strings.HasSuffix(r.URL.Path, "/json"):
		path := strings.TrimSuffix(r.URL.Path, "/json")
		id := path[strings.LastIndex(path, "/")+1:]
		started, ok := d.started[id]
		if !ok {
			http.Error(w, `{"message":"No such container"}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Id": id, "Name": "/" + id, "Config": map[string]any{"Labels": d.labels[id]}, "State": map[string]any{"Status": "exited", "ExitCode": 1, "StartedAt": started, "FinishedAt": "2026-11-03T11:00:00Z"}})
	default:
		http.Error(w, "unexpected Docker route", 404)
	}
}

func ackProducer(t *testing.T, db *database.DB, daemon *ackDaemon) *Producer {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(daemon.serve))
	t.Cleanup(server.Close)
	cli, err := client.New(client.WithHost(server.URL), client.WithAPIVersion("1.41"), client.WithHTTPClient(server.Client()))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, cli.Close()) })
	setting, err := settings.NewSettingsService(t.Context(), db)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, setting.Stop(context.WithoutCancel(t.Context()))) })
	producer := NewProducer(db, docker.NewDockerClientService(t.Context(), db, &config.Config{Environment: "test"}, setting).WithClient(cli), setting)
	producer.inspectTimeout = 200 * time.Millisecond
	producer.hostSample = func(context.Context) (dto.HostSample, error) { return fixtureSample().Host, nil }
	return producer
}

func ackRows(t *testing.T, db *database.DB) map[string]bool {
	t.Helper()
	var rows []runtimeintent.Row
	require.NoError(t, db.Find(&rows).Error)
	keys := map[string]bool{}
	for _, r := range rows {
		keys[r.ContainerID+"@"+r.StartedAt] = true
	}
	return keys
}

func intents(sample dto.Sample) map[string]bool {
	out := map[string]bool{}
	for _, c := range sample.Containers {
		out[c.ID] = c.StopIntent
	}
	return out
}

// A3: generations are equality tokens. A mismatched or vanished candidate is
// deleted by its full key; a row written after the candidate read survives,
// even when its generation looks older (daemon clock step); a timeout keeps.
func TestStopAcknowledgementCandidateCleanup(t *testing.T) {
	db := historyDB(t)
	recorded := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	seed := []runtimeintent.Row{
		{ContainerID: "current", StartedAt: "2026-11-03T10:00:00Z"},
		{ContainerID: "restarted", StartedAt: "2026-11-03T09:00:00Z"},
		{ContainerID: "stepped", StartedAt: "2026-11-03T10:00:00Z"},
		{ContainerID: "removed", StartedAt: "2026-11-03T10:00:00Z"},
		{ContainerID: "lagging", StartedAt: "2026-11-03T10:00:00Z"},
	}
	require.NoError(t, runtimeintent.Record(t.Context(), db, seed, recorded))
	daemon := &ackDaemon{started: map[string]string{
		"current":   "2026-11-03T10:00:00Z",
		"restarted": "2026-11-03T11:00:00Z",
		// The daemon clock stepped back: the current generation looks older than the acknowledged one.
		"stepped": "2026-11-03T08:00:00Z",
		"late":    "2026-11-03T10:00:00Z",
	}, slow: "lagging"}
	daemon.onList = func() {
		// Written while the sample runs: a new generation for a listed container, an older-looking one for
		// another and a row for a container the list does not contain yet.
		require.NoError(t, runtimeintent.Record(context.Background(), db, []runtimeintent.Row{
			{ContainerID: "late", StartedAt: "2026-11-03T10:00:00Z"},
			{ContainerID: "restarted", StartedAt: "2026-11-03T07:00:00Z"},
			{ContainerID: "created-later", StartedAt: "0001-01-01T00:00:00Z"},
		}, recorded))
	}
	sample, err := ackProducer(t, db, daemon).Sample(t.Context())
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"current": true, "restarted": false, "stepped": false, "late": true}, intents(sample))
	require.Equal(t, map[string]bool{
		"current@2026-11-03T10:00:00Z":       true,
		"lagging@2026-11-03T10:00:00Z":       true,
		"late@2026-11-03T10:00:00Z":          true,
		"restarted@2026-11-03T07:00:00Z":     true,
		"created-later@0001-01-01T00:00:00Z": true,
	}, ackRows(t, db))

	// The next sample treats the rows written during the first one as candidates.
	sample, err = ackProducer(t, db, &ackDaemon{started: map[string]string{"current": "2026-11-03T10:00:00Z", "late": "2026-11-03T10:00:00Z", "restarted": "2026-11-03T11:00:00Z"}}).Sample(t.Context())
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"current": true, "late": true, "restarted": false}, intents(sample))
	require.Equal(t, map[string]bool{"current@2026-11-03T10:00:00Z": true, "late@2026-11-03T10:00:00Z": true}, ackRows(t, db))
}

// A10: a row from before migration 010 keeps the previous start-time rule once:
// a container not started since the row becomes acknowledged by generation, a
// restarted one loses the row.
func TestStopAcknowledgementLegacyRowsConvert(t *testing.T) {
	db := historyDB(t)
	recorded := time.Date(2026, 11, 3, 10, 30, 0, 0, time.UTC)
	for _, id := range []string{"stopped", "restarted", "removed"} {
		require.NoError(t, db.Create(&runtimeintent.Row{ContainerID: id, ContainerName: id, RecordedAt: recorded}).Error)
	}
	daemon := &ackDaemon{started: map[string]string{"stopped": "2026-11-03T10:00:00.123456789Z", "restarted": "2026-11-03T11:00:00Z"}}
	sample, err := ackProducer(t, db, daemon).Sample(t.Context())
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"stopped": true, "restarted": false}, intents(sample))
	require.Equal(t, map[string]bool{"stopped@2026-11-03T10:00:00.123456789Z": true}, ackRows(t, db))
	sample, err = ackProducer(t, db, daemon).Sample(t.Context())
	require.NoError(t, err)
	require.Equal(t, map[string]bool{"stopped": true, "restarted": false}, intents(sample))
}

// A2: operations may finish in any order; both generations stay and only the
// current one acknowledges.
func TestStopAcknowledgementRecordOrder(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		db := historyDB(t)
		older := runtimeintent.Row{ContainerID: "app", StartedAt: "2026-11-03T09:00:00Z", ContainerName: "old"}
		newer := runtimeintent.Row{ContainerID: "app", StartedAt: "2026-11-03T10:00:00Z", ContainerName: "new"}
		first, second := older, newer
		if reverse {
			first, second = newer, older
		}
		require.NoError(t, runtimeintent.Record(t.Context(), db, []runtimeintent.Row{first}, time.Now().UTC()))
		require.NoError(t, runtimeintent.Record(t.Context(), db, []runtimeintent.Row{second}, time.Now().UTC()))
		require.NoError(t, runtimeintent.Record(t.Context(), db, []runtimeintent.Row{{ContainerID: "app", StartedAt: "2026-11-03T10:00:00Z", ContainerName: "duplicate"}}, time.Now().UTC()))
		var rows []runtimeintent.Row
		require.NoError(t, db.Order("started_at").Find(&rows).Error)
		require.Len(t, rows, 2)
		require.Equal(t, "new", rows[1].ContainerName)
		sample, err := ackProducer(t, db, &ackDaemon{started: map[string]string{"app": "2026-11-03T10:00:00Z"}}).Sample(t.Context())
		require.NoError(t, err)
		require.Equal(t, map[string]bool{"app": true}, intents(sample))
	}
}

// A7: the stack condition counts a Compose hook without a config-hash label,
// which the assigned-user detail (Compose ps) does not list.
func TestStopAcknowledgementHookCountsForStackCondition(t *testing.T) {
	db := historyDB(t)
	require.NoError(t, db.Exec(`INSERT INTO projects(id,name,path,status,created_at) VALUES('project','example','/example','running',CURRENT_TIMESTAMP)`).Error)
	daemon := &ackDaemon{started: map[string]string{"hook": "2026-11-03T10:00:00Z"}, labels: map[string]map[string]string{"hook": {"com.docker.compose.project": "example", "com.docker.compose.service": "hook", "com.docker.compose.oneoff": "False"}}}
	sample, err := ackProducer(t, db, daemon).Sample(t.Context())
	require.NoError(t, err)
	require.Len(t, sample.Containers, 1)
	require.Equal(t, "project", sample.Containers[0].ProjectID)
	state, _ := Classify(sample.Containers[0], 0)
	require.Equal(t, dto.Down, state)
	require.Equal(t, dto.Down, stackState([]dto.Condition{{Kind: "container", ProjectID: "project", Condition: state}}, "running"))
}

// Compose labels the containers of "My App" with "myapp".
func TestSampleFindsTheStackOfAnUnusualName(t *testing.T) {
	db := historyDB(t)
	require.NoError(t, db.Exec("INSERT INTO projects(id,name,path,status,created_at) VALUES('stack','My App','/stack','running',CURRENT_TIMESTAMP)").Error)
	daemon := &ackDaemon{started: map[string]string{"app": "2026-11-03T10:00:00Z"}, labels: map[string]map[string]string{"app": {"com.docker.compose.project": "myapp"}}}
	sample, err := ackProducer(t, db, daemon).Sample(t.Context())
	require.NoError(t, err)
	require.Len(t, sample.Containers, 1)
	require.Equal(t, "stack", sample.Containers[0].ProjectID)
}
