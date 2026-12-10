// Source: getarcaneapp/arcane/backend/pkg/projects/cmds.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; functional cut: removed GitOps and saved Git repositories; log-only structured source delivery; M18 scoped orphan preservation. #833: stack root for a COMPOSE_FILE base in a subfolder.

package projects

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	composetypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/cmd/display"
	"github.com/docker/compose/v5/pkg/api"
	"github.com/docker/compose/v5/pkg/compose"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/registry"
	"github.com/moby/moby/client"
	"go.getarcane.app/docker"
	kit "go.getarcane.app/kit/pkg"

	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/timeouts"
	"github.com/florianfinn/docklet-next/backend/pkg/utils"
)

// defaultComposeTimeout is applied to compose operations that have been
// detached from the HTTP request context. It must be generous enough to
// cover large image pulls + health-check waits.
const defaultComposeTimeout = 30 * time.Minute

// detachFromHTTPContextInternal creates a new context derived from
// context.WithoutCancel(parent) that carries any values from the parent
// (such as types.ProgressWriterKey) but is **not** cancelled or
// deadline-bounded by the parent. This allows compose operations to survive
// HTTP request timeouts and proxy deadline cancellations. A standalone timeout
// is applied so the operation cannot run forever. See #1209.
func detachFromHTTPContextInternal(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if utils.IsAppLifecycleContext(parent) {
		return context.WithTimeout(parent, timeout)
	}
	ctx := context.WithoutCancel(parent)
	return context.WithTimeout(ctx, timeout)
}

func ComposeRestart(ctx context.Context, proj *composetypes.Project, services []string) error {
	restartCtx, cancel := detachFromHTTPContextInternal(ctx, defaultComposeTimeout)
	defer cancel()

	c, err := NewClient(restartCtx, "", nil, nil)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()

	return c.svc.Restart(restartCtx, proj.Name, api.RestartOptions{Project: proj, Services: services})
}

func ComposeStop(ctx context.Context, proj *composetypes.Project, services []string) error {
	if len(services) == 0 {
		return nil
	}
	stopCtx, cancel := detachFromHTTPContextInternal(ctx, defaultComposeTimeout)
	defer cancel()

	c, err := NewClient(stopCtx, "", nil, nil)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()

	return c.svc.Stop(stopCtx, proj.Name, api.StopOptions{Services: services})
}

type preserveComposeOrphansKey struct{}

// WithComposeOrphansPreserved prevents a scoped lifecycle deployment from
// removing containers omitted from its model, including environment opt-ins.
func WithComposeOrphansPreserved(ctx context.Context) context.Context {
	return context.WithValue(ctx, preserveComposeOrphansKey{}, true)
}

func ComposeUp(ctx context.Context,
	proj *composetypes.Project,
	services []string,
	removeOrphans,
	forceRecreate,
	recreateVolumes bool,
	authConfigs map[string]registry.AuthConfig,
	waitTimeout time.Duration,
) error {
	selected, err := SelectServices(proj, services)
	if err != nil {
		return err
	}
	proj = selected
	if waitTimeout <= 0 {
		waitTimeout = timeouts.DefaultDeployWait
	}

	// Detach from the HTTP request context so that proxy timeouts and client
	// disconnects do not cancel a long-running compose up. See #1209. The
	// operation deadline must exceed the configured wait, otherwise a Deploy
	// Wait Timeout above defaultComposeTimeout would be cut short; the extra
	// defaultComposeTimeout leaves room for image pulls and container creation
	// that happen before the wait starts.
	composeCtx, cancel := detachFromHTTPContextInternal(ctx, waitTimeout+defaultComposeTimeout)
	defer cancel()

	// Compose prompts before recreating a volume whose config diverged (data
	// loss). Only answer yes when the caller explicitly opted in; otherwise the
	// default prompt declines and logs the question.
	var prompt compose.Prompt
	if recreateVolumes {
		prompt = compose.AlwaysOkPrompt()
	}

	// COMPOSE_* deployment variables ride on the loaded project's environment.
	// Selection errors were already surfaced at load, so parse best-effort here.
	envOpts, _ := ParseComposeEnvOptions(ModelStackRoot(proj), EnvMap(proj.Environment))

	var clientOptions []composeClientOptionInternal
	if envOpts.ParallelLimit > 0 {
		clientOptions = append(clientOptions, withComposeServiceOptionsInternal(compose.WithMaxConcurrency(envOpts.ParallelLimit)))
	}

	c, err := NewClient(composeCtx, "", authConfigs, prompt, clientOptions...)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()

	preserveOrphans, _ := composeCtx.Value(preserveComposeOrphansKey{}).(bool)
	upOptions, startOptions := composeUpOptionsInternal(proj, services, removeOrphans, forceRecreate, waitTimeout, envOpts, preserveOrphans)

	h := HealthWaitSkipFromContext(composeCtx)
	if h == nil {
		return c.svc.Up(composeCtx, proj, api.UpOptions{Create: upOptions, Start: startOptions})
	}
	if err := c.svc.Create(composeCtx, proj, upOptions); err != nil {
		return err
	}
	snapshot, err := composeWaitSnapshot(composeCtx, c.dockerCli.Client(), proj.Name)
	if err != nil {
		return err
	}
	startOptions.Wait = false
	if err := c.svc.Start(composeCtx, proj.Name, startOptions); err != nil {
		return err
	}
	if err := composeCtx.Err(); err != nil {
		return err
	}
	waitCtx, waitCancel := context.WithTimeout(composeCtx, waitTimeout)
	defer waitCancel()
	waitCtx = h.begin(waitCtx)
	defer h.cancel(nil)
	var plain api.EventProcessor = &discardWaitEvents{}
	if c.logWriter != nil {
		plain = display.Plain(c.logWriter)
	}
	events := deployEventTee{plain: plain, reporter: DeployReporterFromContext(composeCtx), skip: h}
	err = composeFinalWait(waitCtx, c.dockerCli.Client(), events, proj, snapshot, waitTimeout, h.ready)
	if h.finish(err) {
		return nil
	}
	return err
}

// ComposeCreate force-recreates services without starting them, so a stopped
// container picks up config changes (a recreated namespace provider, for one)
// and stays stopped.
func ComposeCreate(ctx context.Context, proj *composetypes.Project, services []string, authConfigs map[string]registry.AuthConfig) error {
	selected, err := SelectServices(proj, services)
	if err != nil {
		return err
	}
	createCtx, cancel := detachFromHTTPContextInternal(ctx, defaultComposeTimeout)
	defer cancel()

	c, err := NewClient(createCtx, "", authConfigs, nil)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()

	return c.svc.Create(createCtx, selected, api.CreateOptions{Services: services, Recreate: api.RecreateForce, RecreateDependencies: api.RecreateDiverged})
}

func composeUpOptionsInternal(proj *composetypes.Project,
	services []string,
	removeOrphans,
	forceRecreate bool,
	waitTimeout time.Duration,
	envOpts ComposeEnvOptions, preserveOrphans ...bool) (api.CreateOptions,
	api.StartOptions,
) {
	recreatePolicy := kit.Ternary(forceRecreate, api.RecreateForce, api.RecreateDiverged)

	upOptions := api.CreateOptions{
		Services:             services,
		Recreate:             recreatePolicy,
		RecreateDependencies: api.RecreateDiverged,
		// A caller opt-in still wins over COMPOSE_REMOVE_ORPHANS.
		RemoveOrphans: removeOrphans || envOpts.RemoveOrphans,
		IgnoreOrphans: envOpts.IgnoreOrphans,
	}

	if len(preserveOrphans) > 0 && preserveOrphans[0] {
		upOptions.RemoveOrphans = false
		upOptions.IgnoreOrphans = true
	}

	startOptions := api.StartOptions{
		Project:     proj,
		Services:    services,
		Wait:        true,
		WaitTimeout: waitTimeout,
		// CascadeFail ensures that if a dependency fails its health check,
		// the error propagates correctly instead of being ignored
		OnExit: api.CascadeFail,
	}

	return upOptions, startOptions
}

// ComposePs lists a project's compose containers. dockerHost is the
// config-resolved docker host used to reuse the shared read-only compose
// client; empty falls back to a one-shot environment-resolved client.
func ComposePs(ctx context.Context, dockerHost string, proj *composetypes.Project, services []string, all bool) ([]api.ContainerSummary, error) {
	c, shared, err := plainComposeClientInternal(ctx, dockerHost)
	if err != nil {
		return nil, err
	}
	if !shared {
		defer func() { _ = c.Close() }()
	}

	return c.svc.Ps(ctx, proj.Name, api.PsOptions{All: all, Services: services})
}

func ComposeGenerate(ctx context.Context, dockerHost, projectName string, containerIDs []string) (string, error) {
	c, shared, err := plainComposeClientInternal(ctx, dockerHost)
	if err != nil {
		return "", err
	}
	if !shared {
		defer func() { _ = c.Close() }()
	}

	model, err := c.svc.Generate(ctx, api.GenerateOptions{ProjectName: projectName, Containers: containerIDs})
	if err != nil {
		return "", err
	}
	content, err := model.MarshalYAML()
	return string(content), err
}

func ComposeDown(ctx context.Context, proj *composetypes.Project, removeVolumes bool) error {
	downCtx, cancel := detachFromHTTPContextInternal(ctx, defaultComposeTimeout)
	defer cancel()

	c, err := NewClient(downCtx, "", nil, nil)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()

	return c.svc.Down(downCtx, proj.Name, api.DownOptions{RemoveOrphans: true, Volumes: removeVolumes})
}

// ComposeLogs streams a project's logs through the compose service. The
// one-shot client for this call is built with the log-parity wrapper so
// non-TTY containers keep their stderr metadata; deploy, attach, and other
// compose operations use plain clients.
func ComposeLogs(ctx context.Context, projectName string, out io.Writer, follow bool, tail, since, until string, timestamps bool) error {
	c, err := NewClient(ctx, "", nil, nil, streamDemuxedLogsInternal)
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()

	// Structured viewers receive records before Compose text normalization.
	if docker.LogSinkFromContext(ctx) != nil {
		out = nil
	}
	return c.svc.Logs(ctx, projectName, &writerConsumer{out: out}, api.LogOptions{Follow: follow, Tail: tail, Since: since, Until: until, Timestamps: timestamps})
}

// ListGlobalComposeContainers lists every container carrying a compose
// project label. This is a plain ContainerList — no compose service is
// needed — so dockerClient should be the process-wide Docker client
// singleton. When nil (callers wired without one, e.g. tests), a compose
// client for the config-resolved dockerHost is used instead.
func ListGlobalComposeContainers(ctx context.Context, dockerClient client.APIClient, dockerHost string) ([]container.Summary, error) {
	cli := dockerClient
	if cli == nil {
		c, shared, err := plainComposeClientInternal(ctx, dockerHost)
		if err != nil {
			return nil, err
		}
		if !shared {
			defer func() { _ = c.Close() }()
		}
		cli = c.dockerCli.Client()
	}

	filter := make(client.Filters)
	filter = filter.Add("label", "com.docker.compose.project")

	listResult, err := cli.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: filter,
	})
	if err != nil {
		return nil, err
	}

	return listResult.Items, nil
}

// FindComposeServiceContainerID prefers a running service container over a stopped predecessor.
func FindComposeServiceContainerID(ctx context.Context, dockerHost, projectName, serviceName string) (string, error) {
	containers, err := ComposePs(ctx, dockerHost, &composetypes.Project{Name: projectName}, []string{serviceName}, true)
	if err != nil {
		return "", err
	}
	var firstMatch string
	for _, c := range containers {
		if c.Service != serviceName {
			continue
		}
		firstMatch = cmp.Or(firstMatch, c.ID)
		if c.State == "running" {
			return c.ID, nil
		}
	}
	return firstMatch, nil
}

// FindComposeReplica matches a replacement by project, service, and its recorded replica number.
func FindComposeReplica(containers []container.Summary, labels map[string]string) (container.Summary, bool) {
	projectName := docker.ComposeProjectLabel(labels)
	serviceName := docker.ComposeServiceLabel(labels)
	if projectName == "" || serviceName == "" {
		return container.Summary{}, false
	}
	number := strings.TrimSpace(labels[api.ContainerNumberLabel])
	for _, candidate := range containers {
		if docker.ComposeProjectLabel(candidate.Labels) != projectName || docker.ComposeServiceLabel(candidate.Labels) != serviceName {
			continue
		}
		if number != "" && strings.TrimSpace(candidate.Labels[api.ContainerNumberLabel]) != number {
			continue
		}
		return candidate, true
	}
	return container.Summary{}, false
}

// FormatPorts renders compose port publishers as "published:target/proto"
// (or "target/proto" when the port is not published).
func FormatPorts(publishers []api.PortPublisher) []string {
	var ports []string
	for _, pub := range publishers {
		if pub.PublishedPort > 0 {
			ports = append(ports, fmt.Sprintf("%d:%d/%s", pub.PublishedPort, pub.TargetPort, pub.Protocol))
		} else {
			ports = append(ports, fmt.Sprintf("%d/%s", pub.TargetPort, pub.Protocol))
		}
	}
	return uniquePorts(ports)
}

// FormatDockerPorts renders container port summaries in the same shape as
// FormatPorts, for containers Arcane sees outside a compose project.
func FormatDockerPorts(ports []container.PortSummary) []string {
	var res []string
	for _, p := range ports {
		if p.PublicPort == 0 {
			res = append(res, fmt.Sprintf("%d/%s", p.PrivatePort, p.Type))
		} else {
			res = append(res, fmt.Sprintf("%d:%d/%s", p.PublicPort, p.PrivatePort, p.Type))
		}
	}
	return uniquePorts(res)
}

func uniquePorts(values []string) []string {
	var result []string
	for _, value := range values {
		if !slices.Contains(result, value) {
			result = append(result, value)
		}
	}
	return result
}

type discardWaitEvents struct{}

func (*discardWaitEvents) Start(context.Context, string) {}
func (*discardWaitEvents) Done(string, bool)             {}
func (*discardWaitEvents) On(...api.Resource)            {}
