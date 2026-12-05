// Source: github.com/docker/compose/v5@v5.6.0/pkg/compose/{start.go,service_containers.go,containers.go,compose.go,progress.go}
// Revision: 8bf24ebb1edd475dd336075458b079b9900313ead67c581586a477cc0bfa4528
// Retrieved: 2026-12-03
// License: Apache-2.0
// Deviations: Standalone final-wait functions with explicit client/event parameters and caller context cancellation hook; health-wait-skip hooks (expected containers, probe observations, terminal probe result kept over the deadline conversion); required dependencies only; no dry-run branch.
// Additional source hashes: start.go 706af6709fb290bc4d21b2b697c5857d9f7bd18c5f003c050554d542302fc00c;
// containers.go 80011d29d313e7dcb0c012bc47a4371fb5f57dddd82114aa1c45cc94ea9a9ffb;
// compose.go 5354bffefc5c10a194954686b0c1237fada721f73736dee0400e5f82933712a9;
// progress.go 2dee21105b03fe276dd2412f03442998dd502ee1863397a0472506e5c955d61a.

/*
   Copyright 2020 Docker Compose CLI authors

   Licensed under the Apache License, Version 2.0 (the "License");
   you may not use this file except in compliance with the License.
   You may obtain a copy of the License at

       http://www.apache.org/licenses/LICENSE-2.0

   Unless required by applicable law or agreed to in writing, software
   distributed under the License is distributed on an "AS IS" BASIS,
   WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
   See the License for the specific language governing permissions and
   limitations under the License.
*/

package projects

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	types "github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"golang.org/x/sync/errgroup"
)

// composeWaitSnapshot takes the same all-state service snapshot as Compose Start.
func composeWaitSnapshot(ctx context.Context, apiClient client.APIClient, projectName string) ([]container.Summary, error) {
	filters := client.Filters{}
	filters.Add("label", api.ProjectLabel+"="+projectName)
	filters.Add("label", api.ConfigHashLabel)
	filters.Add("label", api.OneoffLabel+"=False")
	res, err := apiClient.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: filters})
	if err != nil {
		return nil, err
	}
	var snapshot []container.Summary
	for _, ctr := range res.Items {
		if composeWaitReplica(ctr) {
			snapshot = append(snapshot, ctr)
		}
	}
	return snapshot, nil
}

func composeWaitReplica(ctr container.Summary) bool {
	oneoff, present := ctr.Labels[api.OneoffLabel]
	return (!present || oneoff == "False") && ctr.Labels[api.HookLabel] == ""
}

// composeFinalWait consumes a fixed snapshot and latches each service independently.
// The caller can cancel a child context to end only this wait; plain cancellation
// is silent, as in Compose. The runtime owner controls only the final wait.
func composeFinalWait(ctx context.Context, apiClient client.APIClient, events api.EventProcessor, project *types.Project, snapshot []container.Summary, waitTimeout time.Duration, setupFinished ...func()) error {
	project = project.WithoutUnresolvedOptionalDependencies()
	if waitTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, waitTimeout)
		defer cancel()
	}
	ctx = context.WithValue(ctx, finalWaitSetupKey{}, setupFinished)
	err := composeWaitDependencies(ctx, apiClient, events, project, snapshot)
	// A terminal probe result keeps its own error even when reporting it outlasted the deadline.
	if known := HealthWaitSkipFromContext(ctx).terminalError(); err != nil && known != nil {
		return known
	}
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("application not healthy after %s", waitTimeout)
	}
	return err
}

type finalWaitSetupKey struct{}

func composeWaitDependencies(ctx context.Context, apiClient client.APIClient, events api.EventProcessor, project *types.Project, snapshot []container.Summary) error {
	eg, ctx := errgroup.WithContext(ctx)
	var tasks []func() error
	for _, service := range project.Services {
		condition := composeWaitCondition(service, project)
		shouldWait, err := composeShouldWait(service.Name, types.ServiceDependency{Condition: condition, Required: true}, project)
		if err != nil {
			return err
		}
		if !shouldWait {
			continue
		}
		var waitingFor []container.Summary
		for _, ctr := range snapshot {
			if ctr.Labels[api.ServiceLabel] == service.Name && composeWaitReplica(ctr) {
				waitingFor = append(waitingFor, ctr)
			}
		}
		composeWaitEvents(events, waitingFor, api.Working, api.StatusWaiting, "")
		if len(waitingFor) == 0 {
			return fmt.Errorf("%s is missing dependency %s", project.Name, service.Name)
		}
		if h := HealthWaitSkipFromContext(ctx); h != nil {
			for _, ctr := range waitingFor {
				h.expect(ctr.ID, service.Name, "Container "+composeWaitName(ctr))
			}
		}
		tasks = append(tasks, func() error {
			return composeWaitDependency(ctx, apiClient, events, service.Name, condition, waitingFor)
		})
	}
	if callbacks, ok := ctx.Value(finalWaitSetupKey{}).([]func()); ok {
		for _, callback := range callbacks {
			callback()
		}
	}
	for _, task := range tasks {
		eg.Go(task)
	}
	err := eg.Wait()
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("timeout waiting for dependencies")
	}
	return err
}

func composeWaitDependency(ctx context.Context, apiClient client.APIClient, events api.EventProcessor, dep, condition string, waitingFor []container.Summary) (err error) {
	defer func() { HealthWaitSkipFromContext(ctx).terminal(err) }()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return ctx.Err()
			}
			return nil
		}
		if condition == types.ServiceConditionCompletedSuccessfully {
			done, code, err := composeServiceCompleted(ctx, apiClient, waitingFor)
			if err != nil {
				return err
			}
			if !done {
				continue
			}
			if code == 0 {
				composeWaitEvents(events, waitingFor, api.Done, api.StatusExited, "")
				return nil
			}
			msg := fmt.Sprintf("service %q didn't complete successfully: exit %d", dep, code)
			composeWaitEvents(events, waitingFor, api.Error, api.StatusError, msg)
			return errors.New(msg)
		}
		done, err := composeServiceHealthy(ctx, apiClient, waitingFor, condition == "running_or_healthy")
		if err != nil {
			if condition == types.ServiceConditionHealthy {
				composeWaitEvents(events, waitingFor, api.Error, api.StatusError, fmt.Sprintf("dependency %s failed to start", dep))
				return fmt.Errorf("dependency failed to start: %w", err)
			}
			return err
		}
		if done {
			composeWaitEvents(events, waitingFor, api.Done, api.StatusHealthy, "")
			return nil
		}
	}
}

func composeWaitEvents(events api.EventProcessor, containers []container.Summary, status api.EventStatus, text, details string) {
	resources := []api.Resource{}
	for _, ctr := range containers {
		resources = append(resources, api.Resource{ID: "Container " + composeWaitName(ctr), Status: status, Text: text, Details: details})
	}
	events.On(resources...)
}

func composeWaitCondition(service types.ServiceConfig, project *types.Project) string {
	for _, services := range project.Services {
		for dependencyService, dependencyConfig := range services.DependsOn {
			if dependencyService == service.Name && dependencyConfig.Condition == types.ServiceConditionCompletedSuccessfully {
				return types.ServiceConditionCompletedSuccessfully
			}
		}
	}
	return "running_or_healthy"
}

func composeShouldWait(serviceName string, dependencyConfig types.ServiceDependency, project *types.Project) (bool, error) {
	if dependencyConfig.Condition == types.ServiceConditionStarted {
		// already managed by InDependencyOrder
		return false, nil
	}
	if service, err := project.GetService(serviceName); err != nil {
		for _, ds := range project.DisabledServices {
			if ds.Name == serviceName {
				// don't wait for disabled service (--no-deps)
				return false, nil
			}
		}
		return false, err
	} else if service.GetScale() == 0 {
		// don't wait for the dependency which configured to have 0 containers running
		return false, nil
	} else if service.Provider != nil {
		// don't wait for provider services
		return false, nil
	}
	return true, nil
}

func composeServiceHealthy(ctx context.Context, apiClient client.APIClient, containers []container.Summary, fallbackRunning bool) (healthy bool, err error) {
	defer func() {
		if err != nil && ctx.Err() == nil {
			HealthWaitSkipFromContext(ctx).fail()
		}
	}()
	for _, ctr := range containers {
		res, err := apiClient.ContainerInspect(ctx, ctr.ID, client.ContainerInspectOptions{})
		if err != nil {
			return false, err
		}
		if h := HealthWaitSkipFromContext(ctx); h != nil {
			h.observe(ctr.ID, res.Container.State, false)
		}
		ctr := res.Container
		name := ctr.Name[1:]

		if ctr.State.Status == container.StateExited {
			return false, fmt.Errorf("container %s exited (%d)", name, ctr.State.ExitCode)
		}

		noHealthcheck := ctr.Config.Healthcheck == nil || (len(ctr.Config.Healthcheck.Test) > 0 && ctr.Config.Healthcheck.Test[0] == "NONE")
		if noHealthcheck && fallbackRunning {
			// Container does not define a health check, but we can fall back to "running" state
			return ctr.State != nil && ctr.State.Status == container.StateRunning, nil
		}

		if ctr.State == nil || ctr.State.Health == nil {
			return false, fmt.Errorf("container %s has no healthcheck configured", name)
		}
		switch ctr.State.Health.Status {
		case container.Healthy:
			// Continue by checking the next container.
		case container.Unhealthy:
			return false, fmt.Errorf("container %s is unhealthy", name)
		case container.Starting:
			return false, nil
		default:
			return false, fmt.Errorf("container %s had unexpected health status %q", name, ctr.State.Health.Status)
		}
	}
	return true, nil
}

func composeServiceCompleted(ctx context.Context, apiClient client.APIClient, containers []container.Summary) (done bool, code int, err error) {
	defer func() {
		if (err != nil || done && code != 0) && ctx.Err() == nil {
			HealthWaitSkipFromContext(ctx).fail()
		}
	}()
	for _, ctr := range containers {
		res, err := apiClient.ContainerInspect(ctx, ctr.ID, client.ContainerInspectOptions{})
		if err != nil {
			return false, 0, err
		}
		if h := HealthWaitSkipFromContext(ctx); h != nil {
			h.observe(ctr.ID, res.Container.State, true)
		}
		if res.Container.State != nil && res.Container.State.Status == container.StateExited {
			return true, res.Container.State.ExitCode, nil
		}
	}
	return false, 0, nil
}

func composeWaitName(c container.Summary) string {
	if len(c.Names) == 0 {
		// corner case, sometime happens on removal. return short ID as a safeguard value
		return c.ID[:12]
	}
	// Names return container canonical name /foo  + link aliases /linked_by/foo
	for _, name := range c.Names {
		if strings.LastIndex(name, "/") == 0 {
			return name[1:]
		}
	}

	return strings.TrimPrefix(c.Names[0], "/")
}
