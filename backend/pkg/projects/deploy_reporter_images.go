// Source: docklet-next/issues/766
// Revision: 872e1e1c23ebb95887ac3a1fb7cb22e8eea3d116
// Retrieved: 2026-12-02
// License: Apache-2.0
// Deviations: Original primary-image outcome observation.

package projects

import (
	"strings"

	"go.getarcane.app/updater/refs"
)

// DeployImageOutcome is an optional deployServices v1 row reason.
type DeployImageOutcome string

const (
	DeployImagePulled  DeployImageOutcome = "pulled"
	DeployImageCurrent DeployImageOutcome = "current"
	DeployImagePresent DeployImageOutcome = "present"
	DeployImageNever   DeployImageOutcome = "never"
	DeployImageSibling DeployImageOutcome = "sibling"
	DeployImageBuilt   DeployImageOutcome = "build"
)

type deployImageOutcome struct {
	ref   string
	value DeployImageOutcome
}

// ObservePrimaryImagePull scopes daemon trailers to an intentional primary pull.
// Calls are sequential in image preparation; dependent pulls must not use this wrapper.
func (r *DeployReporter) ObservePrimaryImagePull(ref string, pull func() error) error {
	if r == nil {
		return pull()
	}
	r.mu.Lock()
	r.pullIntent, r.pullOutcome = ref, ""
	r.mu.Unlock()
	err := pull()
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil && r.pullOutcome != "" {
		for _, service := range r.services {
			effective := service.image
			if bound, ok := r.bindings[service.name]; ok {
				effective = bound.ref
			}
			if sameImageRef(effective, ref) {
				r.imageOutcomeLocked(service.name, effective, DeployImageOutcome(r.pullOutcome))
			}
		}
		// A pin pull can precede the Compose model; its bound service is credited directly.
		for name, bound := range r.bindings {
			if sameImageRef(bound.ref, ref) {
				r.imageOutcomeLocked(name, bound.ref, DeployImageOutcome(r.pullOutcome))
			}
		}
	}
	r.pullIntent, r.pullOutcome = "", ""
	return err
}

func (r *DeployReporter) observeImageTrailer(ref, status string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ref != r.pullIntent || r.pullIntent == "" {
		return
	}
	switch {
	case strings.HasPrefix(status, "Status: Downloaded newer image for "):
		r.pullOutcome = string(DeployImagePulled)
	case strings.HasPrefix(status, "Status: Image is up to date for "):
		r.pullOutcome = string(DeployImageCurrent)
	}
}

// ImageOutcome records a successful local preparation decision for the effective image.
func (r *DeployReporter) ImageOutcome(service, ref string, outcome DeployImageOutcome) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// A pinned service's effective image is its binding; preparation of another reference (the file
	// tag under a forced never policy) must not replace the pin pull's outcome.
	if bound, ok := r.bindings[service]; ok && !sameImageRef(bound.ref, ref) {
		return
	}
	r.imageOutcomeLocked(service, ref, outcome)
}
func (r *DeployReporter) imageOutcomeLocked(service, ref string, outcome DeployImageOutcome) {
	if r.imageOutcomes == nil {
		r.imageOutcomes = map[string]deployImageOutcome{}
	}
	old := r.imageOutcomes[service]
	if old.ref == ref && outcome != DeployImageBuilt && outcome != DeployImageSibling && (old.value == DeployImagePulled || old.value == DeployImageCurrent && outcome == DeployImagePresent) {
		return
	}
	r.imageOutcomes[service] = deployImageOutcome{ref, outcome}
	r.dirty = true
}

// sameImageRef compares references by update identity. That key is empty for digest references (and
// unparsable ones), so those compare exactly: two different pins never share an outcome.
func sameImageRef(a, b string) bool {
	ka, kb := refs.NormalizeImageUpdateRef(a), refs.NormalizeImageUpdateRef(b)
	if ka == "" || kb == "" {
		return a == b
	}
	return ka == kb
}
