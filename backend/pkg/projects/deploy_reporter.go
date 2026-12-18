// Source: docklet-next/issues/567
// Revision: 6ff4ef6a5b6a41d3ee3607b0360b5cf259b2b318
// Retrieved: 2026-11-22
// License: Apache-2.0
// Deviations: Original executor-owned deploy progress observation and behavioural coverage. #655: per-service stage rows. #705: effective build plans.

package projects

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	composetypes "github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/compose/v5/pkg/api"
)

type deployReporterKey struct{}

// DeployReporter observes one executor-owned run. Callbacks are serialized and
// synchronous; the owner joins its periodic flush before the final Flush.
type DeployReporter struct {
	mu                 sync.Mutex
	failures           map[string]deployFailure
	pullIntent         string
	pullOutcome        string
	imageOutcomes      map[string]deployImageOutcome
	phase              string
	pull               deployPullLayers
	pinPull            deployPullLayers
	resources          map[string]deployResource
	services           []deployService
	activity           map[string]any
	activitySeen       bool
	healthWaitSeen     bool
	healthWaitEligible bool
	healthFrozen       bool
	builds             map[string]string
	pullSent           bool
	prepared           bool
	plan               bool
	planBuild          bool
	bindings           map[string]*deployPinBinding
	containers         map[string]*deployStages
	dirty              bool
	lastPatch          time.Time
	now                func() time.Time
	appendPhase        func(string, bool)
	patch              func(map[string]any)
}

type deployResource struct{ label, service string }
type deployService struct {
	name, prefix, custom, image string
	check                       *bool
	planBuild                   bool
	// oneShot: another service waits for this one to complete successfully.
	oneShot bool
}

type deployLayer struct {
	done           bool
	current, total int64
	known          bool
}

func NewDeployReporter(phase func(string, bool), patch func(map[string]any), now func() time.Time) *DeployReporter {
	return &DeployReporter{resources: make(map[string]deployResource), builds: make(map[string]string), bindings: make(map[string]*deployPinBinding), containers: make(map[string]*deployStages), appendPhase: phase, patch: patch, now: now}
}

func WithDeployReporter(ctx context.Context, reporter *DeployReporter) context.Context {
	return context.WithValue(ctx, deployReporterKey{}, reporter)
}

func DeployReporterFromContext(ctx context.Context) *DeployReporter {
	reporter, _ := ctx.Value(deployReporterKey{}).(*DeployReporter)
	return reporter
}

// ConfigureProject binds container observations to services so replicas are
// counted once. Unknown resource names carry no service-count claim. A later
// call replaces the binding, so resolved build image names take effect.
func (r *DeployReporter) ConfigureProject(project *composetypes.Project) {
	if r == nil || project == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plan = true
	r.planBuild = false
	for _, service := range project.Services {
		r.planBuild = r.planBuild || service.Build != nil
	}
	r.services = r.services[:0]
	// Sorted before the cap so repeated binding keeps the same services.
	for _, name := range slices.Sorted(maps.Keys(project.Services)) {
		service := project.Services[name]
		if len(r.services) >= 512 {
			break
		}
		var check *bool
		if hc := service.HealthCheck; hc != nil {
			declared := !hc.Disable && (len(hc.Test) == 0 || hc.Test[0] != "NONE")
			check = &declared
		}
		oneShot := composeWaitCondition(service, project) == composetypes.ServiceConditionCompletedSuccessfully
		r.services = append(r.services, deployService{name: name, prefix: project.Name + "-" + name + "-", custom: service.ContainerName, image: service.Image, check: check, planBuild: service.Build != nil, oneShot: oneShot})
	}
	// Rows wait for the next observation or tick, so the first pull frame keeps its unthrottled patch.
	r.dirty = true
}

func (r *DeployReporter) resourceService(id string) string {
	name := strings.TrimPrefix(id, "Container ")
	if len(r.services) == 0 {
		return name
	}
	// Exact custom names take precedence over generated replica names.
	for _, custom := range []bool{true, false} {
		match := ""
		for _, service := range r.services {
			matches := custom && service.custom != "" && name == service.custom
			if !custom {
				if suffix, ok := strings.CutPrefix(name, service.prefix); ok {
					replica, err := strconv.Atoi(suffix)
					matches = err == nil && replica > 0
				}
			}
			if matches {
				if match != "" {
					return ""
				}
				match = service.name
			}
		}
		if match != "" {
			return match
		}
	}

	return ""
}

func (r *DeployReporter) Phase(phase string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.phase == phase || (phase != "pull" && phase != "deploy") {
		return
	}
	r.phase = phase
	r.appendPhase(phase, false)
	// Only a successful preparation reaches deploy here; PrepareFailed sets the phase without this boundary.
	if phase == "deploy" && !r.prepared {
		r.prepared, r.dirty = true, true
	}
}

// Preparation can fail before any pull is needed. Name that failed operation
// without inventing a pull for a cached image or a never policy.
func (r *DeployReporter) PrepareFailed() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.phase == "" {
		r.phase = "deploy"
		r.appendPhase("deploy", false)
	}
}

func (r *DeployReporter) PullWarning() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.phase == "pull" {
		r.appendPhase("pull", true)
	}
}

var deployLayerID = regexp.MustCompile(`^[a-f0-9]{12,64}$`)

// ObservePull accepts daemon JSON before display formatting. Extraction must not
// reset downloaded bytes; invalid or absent totals suppress the byte projection.
func (r *DeployReporter) ObservePull(image string, frame []byte) {
	if r != nil {
		r.observePull(image, nil, frame)
	}
}

func (r *DeployReporter) observePull(image string, pin *deployPinBinding, frame []byte) {
	var message struct {
		ID     string          `json:"id"`
		Status string          `json:"status"`
		Detail json.RawMessage `json:"progressDetail"`
	}
	if json.Unmarshal(frame, &message) != nil {
		return
	}
	if pin == nil {
		r.observeImageTrailer(image, message.Status)
	}
	if !deployLayerID.MatchString(message.ID) {
		return
	}
	switch message.Status {
	case "Pulling fs layer", "Waiting", "Downloading", "Verifying Checksum", "Download complete", "Extracting", "Pull complete", "Already exists":
	default:
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	changed := r.pull.observe(image, message.ID, message.Status, message.Detail)
	firstPinFrame := false
	if pin != nil && r.bindings[pin.service] == pin {
		first := len(r.pinPull.images[pin.service]) == 0
		changed = r.pinPull.observe(pin.service, message.ID, message.Status, message.Detail) || changed
		firstPinFrame = first && len(r.pinPull.images[pin.service]) > 0
	}
	if changed {
		r.dirty = true
		r.flushLocked(firstPinFrame)
	}
}

// Run totals and bound rows each have the same limits. The row tracker keeps
// only the current attempt per service and releases its layers on rebinding.
type deployPullLayers struct {
	images     map[string]map[string]*deployLayer
	layers     int
	incomplete bool
}

func (p *deployPullLayers) observe(key, id, status string, raw json.RawMessage) bool {
	layers := p.images[key]
	if layers == nil {
		if len(p.images) >= 64 {
			return p.markIncomplete()
		}
		if p.images == nil {
			p.images = make(map[string]map[string]*deployLayer)
		}
		layers = make(map[string]*deployLayer)
		p.images[key] = layers
	}
	layer := layers[id]
	if layer == nil {
		if p.layers >= 512 {
			return p.markIncomplete()
		}
		layer = &deployLayer{}
		layers[id] = layer
		p.layers++
	}
	layer.observe(status, raw)
	return true
}

func (p *deployPullLayers) markIncomplete() bool {
	changed := !p.incomplete
	p.incomplete = true
	return changed
}

func (layer *deployLayer) observe(status string, raw json.RawMessage) {
	if status == "Downloading" {
		var detail struct {
			Current *int64 `json:"current"`
			Total   *int64 `json:"total"`
		}
		layer.known = json.Unmarshal(raw, &detail) == nil && detail.Current != nil && detail.Total != nil && *detail.Current >= 0 && *detail.Total >= 0 && *detail.Current <= *detail.Total
		if layer.known {
			layer.current, layer.total = *detail.Current, *detail.Total
		}
	}
	if status == "Download complete" && layer.known {
		layer.current = layer.total
	}
	if status == "Already exists" && !layer.known {
		// A cached layer transfers nothing; its zero bytes are known, so it cannot hide the other layers' sum.
		layer.known, layer.current, layer.total = true, 0, 0
	}
	if status == "Pull complete" || status == "Already exists" {
		layer.done = true
		if layer.known {
			layer.current = layer.total
		}
	}
}

func saturatingDeployAdd(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

func (r *DeployReporter) pullLocked() map[string]any {
	done := 0
	var current, total int64
	known := r.pull.layers > 0 && !r.pull.incomplete
	for _, layers := range r.pull.images {
		imageDone, imageCurrent, imageTotal, imageKnown := deployLayerSum(layers)
		done, known = done+imageDone, known && imageKnown
		current, total = saturatingDeployAdd(current, imageCurrent), saturatingDeployAdd(total, imageTotal)
	}
	result := map[string]any{"v": 1, "images": len(r.pull.images), "layersDone": done, "layersTotal": r.pull.layers}
	if known {
		result["bytesDone"], result["bytesTotal"] = current, total
	}
	return result
}

// Resource events are observations inside deploy, never successful trace steps.
func (r *DeployReporter) On(events ...api.Resource) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.phase != "deploy" {
		return
	}
	for _, event := range events {
		r.observeStage(event)
		if event.Status != api.Working {
			active, exists := r.resources[event.ID]
			delete(r.resources, event.ID)
			if exists && r.activity != nil && r.activity["label"] == active.label {
				count := r.activeServices(active.label)
				r.activity = nil
				if count > 0 {
					r.activity = map[string]any{"v": 1, "label": active.label, "services": count}
				}
				r.dirty = true
			}
			continue
		}
		label := ""
		switch event.Text {
		case api.StatusCreating, "Recreate", "Recreating":
			label = "create"
		case api.StatusStopping:
			label = "stop"
		case api.StatusStarting:
			label = "start"
		case api.StatusWaiting:
			label = "wait"
		}
		// Compose also reports networks and volumes; only container work is service activity.
		if label == "" || len(event.ID) > 256 || len(event.ID) < 11 || event.ID[:10] != "Container " {
			continue
		}
		if _, exists := r.resources[event.ID]; !exists && len(r.resources) >= 512 {
			continue
		}
		service := r.resourceService(event.ID)
		if service == "" {
			continue
		}
		r.resources[event.ID] = deployResource{label: label, service: service}
		count := r.activeServices(label)
		r.activity = map[string]any{"v": 1, "label": label, "services": count}
		r.activitySeen = true
		r.dirty = true
	}
	r.flushLocked(false)
}

func (r *DeployReporter) activeServices(label string) int {
	observed := make(map[string]bool)
	for _, active := range r.resources {
		if active.label == label {
			observed[active.service] = true
		}
	}
	return len(observed)
}

// Flush publishes pending observations at most once per second; final bypasses
// the throttle once, after all producers have joined and before settlement.
func (r *DeployReporter) Flush(final bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.flushLocked(final)
}

func (r *DeployReporter) flushLocked(force bool) {
	// The first pull counts bypass the throttle, even after earlier row-only patches.
	firstPull := r.pull.layers > 0 && !r.pullSent
	if !r.dirty || (!force && !firstPull && !r.lastPatch.IsZero() && r.now().Sub(r.lastPatch) < time.Second) {
		return
	}
	patch := map[string]any{}
	if r.pull.layers > 0 {
		patch["deployPull"] = r.pullLocked()
		r.pullSent = true
	}
	if r.healthWaitSeen {
		patch["healthWait"] = nil
		if r.healthWaitEligible {
			patch["healthWait"] = map[string]any{"skippable": true}
		}
	}
	if r.activitySeen {
		patch["deployActivity"] = r.activity
	}
	if len(r.services) > 0 || len(r.bindings) > 0 {
		patch["deployServices"] = r.servicesLocked()
	}
	r.patch(patch)
	r.lastPatch = r.now()
	r.dirty = false
}

type deployEventTee struct {
	plain    api.EventProcessor
	reporter *DeployReporter
	skip     *HealthWaitSkip
}

func (t deployEventTee) Start(ctx context.Context, operation string) { t.plain.Start(ctx, operation) }
func (t deployEventTee) On(events ...api.Resource) {
	t.skip.ConfirmedEvents(events...)
	t.reporter.On(events...)
	t.plain.On(events...)
}
func (t deployEventTee) Done(operation string, success bool) { t.plain.Done(operation, success) }
