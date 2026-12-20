// Source: docklet-next/issues/901
// Revision: f93a1614fa6f1ec8c0e4ee8a6ac1d8b6be5d0ae2
// Retrieved: 2026-12-20
// License: Apache-2.0
// Deviations: Original healthcheck output read for due unhealthy notices.

package history

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/florianfinn/docklet-next/backend/internal/environment"
	"github.com/florianfinn/docklet-next/types/base"
	containerdto "github.com/florianfinn/docklet-next/types/container"
	dto "github.com/florianfinn/docklet-next/types/history"
	"github.com/moby/moby/client"
)

const (
	healthOutputLimit   = 200
	healthOutputTimeout = 10 * time.Second
)

// unhealthyNoticeDue: one notice per unhealthy period after 10 minutes; a notice of an earlier
// period starts the 60-minute quiet time.
func unhealthyNoticeDue(notifiedAt *int64, since, now int64) bool {
	earlier := notifiedAt == nil || (*notifiedAt < since && now-*notifiedAt >= int64(time.Hour/time.Second))
	return now-since >= int64(10*time.Minute/time.Second) && earlier
}

// healthOutputs reads the last healthcheck output of failing-healthcheck containers whose notice is
// due in this minute, outside the minute transaction. A read failure only omits the output.
func (s *Service) healthOutputs(ctx context.Context, host environment.Environment, now time.Time, sample dto.Sample) map[string]string {
	if !slices.ContainsFunc(sample.Containers, func(c dto.ContainerSample) bool { return c.Health == "unhealthy" }) {
		return nil
	}
	rows := []conditionRow{}
	if err := s.db.WithContext(ctx).Where("host_id=? AND kind='container' AND revision=?", host.ID, hostRevision(host)).Find(&rows).Error; err != nil {
		return nil
	}
	prior := map[string]conditionRow{}
	for _, row := range rows {
		prior[row.EntityID] = row
	}
	readCtx, cancel := context.WithTimeout(ctx, healthOutputTimeout)
	defer cancel()
	out := map[string]string{}
	for _, c := range sample.Containers {
		row, ok := prior[c.ID]
		if c.Health != "unhealthy" || !ok || row.UnhealthySince == nil || !unhealthyNoticeDue(row.UnhealthyNotifiedAt, *row.UnhealthySince, now.Unix()) {
			continue
		}
		if text := oneLine(s.healthOutput(readCtx, host, c.ID)); text != "" {
			out[c.ID] = text
		}
	}
	return out
}

// readHealthOutput inspects one container: hub-local through Docker, Direct and Edge through the
// agent's container read. It returns the output of the newest healthcheck run.
func (s *Service) readHealthOutput(ctx context.Context, host environment.Environment, id string) string {
	if host.ID == "0" {
		if s.producer == nil {
			return ""
		}
		cli, err := s.producer.getClient(ctx)
		if err != nil {
			return ""
		}
		inspected, err := cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil || inspected.Container.State == nil || inspected.Container.State.Health == nil {
			return ""
		}
		log := inspected.Container.State.Health.Log
		if len(log) == 0 || log[len(log)-1] == nil {
			return ""
		}
		return log[len(log)-1].Output
	}
	if s.environments == nil {
		return ""
	}
	return agentHealthOutput(ctx, func(ctx context.Context, path string, out any) error {
		return s.environments.ProxyJSONRequestForEnvironment(ctx, host, http.MethodGet, path, nil, out)
	}, id)
}

// agentHealthOutput reads the newest healthcheck output through the agent's container read.
func agentHealthOutput(ctx context.Context, get func(context.Context, string, any) error, id string) string {
	var response base.ApiResponse[containerdto.Details]
	if err := get(ctx, "/api/environments/0/containers/"+url.PathEscape(id), &response); err != nil || !response.Success || response.Data.State.Health == nil {
		return ""
	}
	log := response.Data.State.Health.Log
	if len(log) == 0 {
		return ""
	}
	return log[len(log)-1].Output
}

// oneLine turns control characters and whitespace runs into single spaces and cuts the result to
// healthOutputLimit characters, ending a cut text with an ellipsis.
func oneLine(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) <= healthOutputLimit {
		return string(runes)
	}
	return strings.TrimRight(string(runes[:healthOutputLimit-1]), " ") + "…"
}
