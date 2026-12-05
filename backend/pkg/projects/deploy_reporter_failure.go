// Source: docklet-next/issues/764
// Revision: 99e6556a0396a3d3a1603304a609c2d3e82c6371
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original Compose wait failure projection; no run classification changes.

package projects

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

type deployFailure struct {
	kind     string
	exitCode int
}

var composeWaitFailure = regexp.MustCompile(`^container ([^\s]+) (is unhealthy|exited \(([0-9]+)\))$`)

// ObserveUpFailure reads original SDK errors, including wrapped and joined errors.
// Only Compose wait verdicts are projected; arbitrary daemon errors remain raw output.
func (r *DeployReporter) ObserveUpFailure(err error) {
	if r == nil || err == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.services) == 0 {
		return
	}
	if r.failures == nil {
		r.failures = make(map[string]deployFailure)
	}
	var visit func(error)
	visit = func(err error) {
		if err == nil {
			return
		}
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			for _, child := range joined.Unwrap() {
				visit(child)
			}
			return
		}
		if wrapped, ok := err.(interface{ Unwrap() error }); ok {
			visit(wrapped.Unwrap())
			return
		}
		text := err.Error()
		if match := composeWaitFailure.FindStringSubmatch(text); match != nil {
			name := r.resourceService(match[1])
			if name == "" {
				return
			}
			failure := deployFailure{kind: "unhealthy"}
			if match[3] != "" {
				code, err := strconv.Atoi(match[3])
				if err != nil {
					return
				}
				failure = deployFailure{kind: "exited", exitCode: code}
			}
			r.failures[name] = failure
			r.dirty = true
		} else if duration, ok := strings.CutPrefix(text, "application not healthy after "); ok {
			if _, err := time.ParseDuration(duration); err != nil {
				return
			}
			for id, stages := range r.containers {
				if stages.health != deployStageRunning || stages.completed {
					continue
				}
				name := r.stageService(id)
				if name == "" {
					continue
				}
				if _, exists := r.failures[name]; !exists {
					r.failures[name] = deployFailure{kind: "timeout"}
					r.dirty = true
				}
			}
		}
	}
	visit(err)
}
