// Source: docklet-next/issues/885
// Revision: 30948acfbeafd864883533e0caca514a9970e807
// Retrieved: 2026-12-19
// License: Apache-2.0
// Deviations: Original M64 agent restart with an unreadable backup state (W5).

package system

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/environment"
	"github.com/florianfinn/docklet-next/backend/pkg/remenv"
	"github.com/florianfinn/docklet-next/types/base"
	"github.com/florianfinn/docklet-next/types/contract"
	dto "github.com/florianfinn/docklet-next/types/environment"
	"github.com/stretchr/testify/require"
)

const ackBody = `{"acknowledgeBackupStateUnknown":true}`

func (f *restartTransportFixture) failRead(err error) { f.busyErr.Store(&err) }

// postAgent sends the restart straight to the agent receiver as a hub would.
func (f *restartTransportFixture) postAgent(t *testing.T, header, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/system/agent/restart", strings.NewReader(body))
	req.Header.Set(remenv.HeaderAgentToken, "example")
	if header != "" {
		req.Header.Set("X-Docklet-Hub-Contract", header)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	f.agent.ServeHTTP(rec, req)
	var problem dto.HostProblem
	if rec.Code != 202 {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &problem), rec.Body.String())
	}
	return rec.Code, problem.Code
}

// postHub starts a hub restart run, optionally acknowledging an unreadable backup state.
func (f *restartTransportFixture) postHub(t *testing.T, acknowledge bool) dto.AgentRestartRun {
	t.Helper()
	body := ""
	if acknowledge {
		body = ackBody
	}
	req := httptest.NewRequest("POST", "/api/environments/example-host/agent/restart", strings.NewReader(body))
	if acknowledge {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	f.hub.ServeHTTP(rec, req)
	require.Equal(t, 202, rec.Code, rec.Body.String())
	var out base.ApiResponse[dto.AgentRestartRun]
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	return out.Data
}

// settle waits until the run left reserved and sent, so a wrong outcome fails an
// assertion instead of a wait for one expected state.
func (f *restartTransportFixture) settle(t *testing.T, id string) dto.AgentRestartRun {
	t.Helper()
	timeout := time.NewTimer(15 * time.Second)
	defer timeout.Stop()
	for {
		run := f.read(t, id)
		if run.State != "reserved" && run.State != "sent" {
			return run
		}
		select {
		case <-f.changes:
		case <-timeout.C:
			t.Fatalf("restart still %s", run.State)
		}
	}
}

func (f *restartTransportFixture) seen() (string, string) {
	header, _ := f.header.Load().(string)
	body, _ := f.body.Load().(string)
	return header, body
}

// B5.1, B5.2, B5.4 (agent side): proven busy always refuses with host.busy; an
// unreadable state is host.backup-state-unknown for hubs from 35, acknowledgeable;
// without the header the agent keeps host.busy.
func TestAgentRestartUnreadableBackupStateDecision(t *testing.T) {
	readErr := errors.New("synthetic backup store read failure")
	selfUpdate := &dto.HostProblem{Code: "host.busy", Status: 409}
	cases := []struct {
		name         string
		busy         bool
		err          error
		header, body string
		status       int
		code         string
	}{
		{name: "busy and error", busy: true, err: readErr, header: "35", status: 409, code: "host.busy"},
		{name: "error only", err: readErr, header: "35", status: 409, code: "host.backup-state-unknown"},
		{name: "self-update problem", busy: true, err: selfUpdate, header: "35", status: 409, code: "host.busy"},
		{name: "acknowledged unreadable", err: readErr, header: "35", body: ackBody, status: 202},
		{name: "acknowledged proven busy", busy: true, header: "35", body: ackBody, status: 409, code: "host.busy"},
		{name: "acknowledged busy and error", busy: true, err: readErr, header: "35", body: ackBody, status: 409, code: "host.busy"},
		{name: "no header", err: readErr, status: 409, code: "host.busy"},
		{name: "no header acknowledged", err: readErr, body: ackBody, status: 409, code: "host.busy"},
		{name: "hub 34", err: readErr, header: "34", body: ackBody, status: 409, code: "host.busy"},
		{name: "non-canonical header", err: readErr, header: "035", status: 409, code: "host.busy"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newRestartTransportFixture(t)
			f.busy.Store(tc.busy)
			if tc.err != nil {
				f.failRead(tc.err)
			}
			status, code := f.postAgent(t, tc.header, tc.body)
			require.Equal(t, tc.status, status)
			require.Equal(t, tc.code, code)
		})
	}
}

// B5.1 producer: only a self-update problem stays proven busy; any other read error is (false, err).
func TestRestartWorkReadKeepsOnlyProvenBusy(t *testing.T) {
	readErr := errors.New("synthetic backup store read failure")
	problem := &dto.HostProblem{Code: "host.busy", Status: 409}
	for _, tc := range []struct {
		busy     bool
		err      error
		wantBusy bool
	}{{true, nil, true}, {false, nil, false}, {true, readErr, false}, {false, readErr, false}, {true, problem, true}} {
		busy, err := restartWorkRead(func(context.Context) (bool, error) { return tc.busy, tc.err })(t.Context())
		require.Equal(t, tc.wantBusy, busy, "busy=%v err=%v", tc.busy, tc.err)
		require.Equal(t, tc.err, err)
	}
	require.Nil(t, restartWorkRead(nil))
}

func startRestartHub(t *testing.T, f *restartTransportFixture, mode string) {
	t.Helper()
	if mode == "direct" {
		agent := httptest.NewServer(f.agent)
		t.Cleanup(agent.Close)
		f.startHub(t, agent.URL, false)
		return
	}
	startBusyEdgeAgent(t, f)
	f.startHub(t, "edge://example", true)
}

// B5.3: the hub refuses with the new code, then an acknowledged run carries the
// contract header and the body to the agent over Direct and Edge and restarts it.
func TestRestartAcknowledgementReachesAgentDirectAndEdge(t *testing.T) {
	for _, mode := range []string{"direct", "edge"} {
		t.Run(mode, func(t *testing.T) {
			f := newRestartTransportFixture(t)
			startRestartHub(t, f, mode)
			f.failRead(errors.New("synthetic backup store read failure"))
			refused := f.settle(t, f.postHub(t, false).RunID)
			require.Equal(t, "failed", refused.State)
			require.Equal(t, "host.backup-state-unknown", refused.Code)
			header, body := f.seen()
			require.Equal(t, strconv.Itoa(contract.AgentHubVersion), header)
			require.Empty(t, body)

			run := f.postHub(t, true)
			accepted := f.settle(t, run.RunID)
			header, body = f.seen()
			require.Equal(t, strconv.Itoa(contract.AgentHubVersion), header)
			require.JSONEq(t, ackBody, body)
			require.Equal(t, "awaiting", accepted.State)
			require.EqualValues(t, 2, f.postCalls.Load())
			close(f.release)
			select {
			case <-f.restarted:
			case <-time.After(5 * time.Second):
				t.Fatal("the acknowledged restart did not reach Docker")
			}
		})
	}
}

// B5.4 (hub side): an acknowledged run to a v34 agent sends the header but no body;
// the agent's own refusal decides.
func TestRestartAcknowledgementNeverReachesV34Agent(t *testing.T) {
	for _, mode := range []string{"direct", "edge"} {
		t.Run(mode, func(t *testing.T) {
			f := newRestartTransportFixture(t)
			f.contract.Store(34)
			startRestartHub(t, f, mode)
			f.failRead(errors.New("synthetic backup store read failure"))
			run := f.postHub(t, true)
			refused := f.settle(t, run.RunID)
			header, body := f.seen()
			require.Equal(t, strconv.Itoa(contract.AgentHubVersion), header)
			require.Empty(t, body, "a v34 agent never receives the acknowledgement body")
			require.Equal(t, "failed", refused.State)
			require.Equal(t, "host.backup-state-unknown", refused.Code, "the receiver under test still sees the current hub contract")
		})
	}
}

// B5.5: the acknowledgement lives in memory only. A run reserved before a hub
// restart is interrupted without any send; the next request carries no body
// and the agent refuses again.
func TestRestartAcknowledgementDoesNotSurviveHubRestart(t *testing.T) {
	f := newRestartTransportFixture(t)
	agent := httptest.NewServer(f.agent)
	t.Cleanup(agent.Close)
	f.startHub(t, agent.URL, false)
	f.failRead(errors.New("synthetic backup store read failure"))
	f.holdHealth.Store(true)
	run := f.postHub(t, true)
	require.Equal(t, "reserved", run.State)
	f.service.StopAgentRestarts()
	var row environment.AgentRestartRequest
	require.NoError(t, f.db.First(&row, "run_id=?", run.RunID).Error)
	require.Equal(t, "reserved", row.State, "the acknowledged run had not been sent")

	f.holdHealth.Store(false)
	life, cancel := context.WithCancel(t.Context())
	t.Cleanup(func() { cancel(); f.service.StopAgentRestarts() })
	require.NoError(t, f.service.StartAgentRestarts(life))
	interrupted := f.settle(t, run.RunID)
	require.Zero(t, f.postCalls.Load(), "a recovered run never sends")
	require.Equal(t, "failed", interrupted.State)
	require.Equal(t, "agent.restart-interrupted", interrupted.Code)

	again := f.settle(t, f.postHub(t, false).RunID)
	require.Equal(t, "host.backup-state-unknown", again.Code)
	_, body := f.seen()
	require.Empty(t, body)
	require.EqualValues(t, 1, f.postCalls.Load())
	select {
	case <-f.restarted:
		t.Fatal("a refused restart reached Docker")
	case <-time.After(200 * time.Millisecond):
	}
}
