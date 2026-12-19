// Source: docklet-next/docs/design/images-updates.md
// Revision: 361c54cb8d087b7d531ff8bb4dd1acae82f5f534
// Retrieved: 2026-10-24
// License: Apache-2.0
// Deviations: Original PR1 image and registry safety implementation for issue #229. M21 #438: candidate scans and verified manifest binding; M24 recovery and suppression problem codes. M60 #841: stable version defaults, explicit automatic version eligibility and regression evidence.

package image

import (
	"encoding/json"
	"errors"
	"github.com/distribution/reference"
	"reflect"
	"slices"
	"strings"
)

// OperationError is the neutral contract shared by image and registry surfaces.
type OperationError struct {
	Status  int     `json:"-"`
	Success bool    `json:"success"`
	Problem Problem `json:"error"`
}
type Problem struct {
	Code    string                  `json:"code" enum:"compose.env-attribution-unavailable,compose.drift-unavailable,compose.revision-conflict,compose.label-edit-unsupported,agent.unavailable,container.origin-locked,container.recreate-ambiguous,container.recreate-recovered,deploy.point-unavailable,deploy.point-no-baseline,image.active-update-protected,image.busy,image.changed,image.in-use,image.invalid-archive,image.invalid-prune,image.invalid-reference,image.load-failed,image.not-found,image.prune-failed,image.pull-failed,image.remove-failed,image.reserved-reference,image.restore-point-protected,image.system-protected,image.tag-failed,image.usage-unavailable,registry.authentication-failed,registry.authentication-required,registry.credential-unavailable,registry.exists,registry.inline-credentials-not-allowed,registry.invalid-config,registry.not-found,registry.persistence-failed,registry.rate-limited,registry.sync-failed,registry.unavailable,runtime.target-unavailable,runtime.invalid-acknowledgement,restore.deploy-failed,restore.image-mismatch,restore.in-use,restore.not-found,restore.shared-reference,restore.unavailable,settings.invalid-time-zone,update.agent-local-job-disabled,update.auto-excluded,update.baseline-unavailable,update.check-unavailable,update.config-drift,update.deploy-failed,update.image-binding-unsupported,update.invalid-policy,update.invalid-target,update.path-retired,update.permission-denied,update.persistence-failed,update.policy-changed,update.requires-hub-update,update.schedule-hub-owned,update.schedule-owner-unset,update.service-coupled,update.snapshot-unavailable,update.system-version-unknown,update.candidate-changed,update.target-changed,update.target-not-found,update.unstable,update.auto-restored,update.auto-restore-failed,update.auto-restore-unavailable,update.interrupted,update.candidate-failed,update.minimum-age,restore.files-changed,container.auto-remove,compose.image-drift,deploy.rebuild-unsupported-agent,runtime.parent-unresolved"`
	Message string                  `json:"message"`
	Blocker *RuntimeIdentityBlocker `json:"blocker,omitempty"`
	// Binding explains an update.image-binding-unsupported refusal (#594); absent for every other code and from older agents.
	Binding *Binding `json:"binding,omitempty"`
	// Unreadable names the input of an update.snapshot-unavailable refusal; absent otherwise and from hubs below contract 35.
	Unreadable *Unreadable `json:"unreadable,omitempty"`
	// Parent explains a confirmable runtime.parent-unresolved refusal; absent otherwise and for peers below contract 35.
	Parent *RuntimeParentWarning `json:"parent,omitempty"`
	// EnvUnreadable names the unreadable stack .env of a runtime.target-unavailable admission refusal; absent otherwise and for peers below contract 35.
	EnvUnreadable *RuntimeEnvUnreadable `json:"envUnreadable,omitempty"`
}

// Binding names why Docklet cannot rewrite an image reference safely, for the project or one service.
type Binding struct {
	Scope   string `json:"scope" enum:"project,service"`
	Service string `json:"service,omitzero" maxLength:"128"`
	Reason  string `json:"reason" enum:"variable-reference,variable-shape,variable-external,variable-shared,digest-pinned,build-service,include-extends,multiple-compose-files,outside-project,shared-image-anchor,nested-compose-file,unwritable-file,unparsable,file-missing"`
	// Variable is the name of the variable an image is set through; never its value.
	Variable string `json:"variable,omitzero" pattern:"^[A-Za-z_][A-Za-z0-9_]{0,127}$"`
	// Path names an input as written in Compose, or the stack-relative interpolation file.
	Path        string   `json:"path,omitzero" maxLength:"512"`
	Shape       string   `json:"shape,omitzero" enum:"whole,tag"`
	TargetValue string   `json:"targetValue,omitzero" maxLength:"512"`
	SharedWith  []string `json:"sharedWith,omitempty" maxItems:"8"`
}

// ValidProblemCode uses the wire schema's narrower set, rather than run reasons.
func ValidProblemCode(code string) bool {
	field, _ := reflect.TypeFor[Problem]().FieldByName("Code")
	return slices.Contains(strings.Split(field.Tag.Get("enum"), ","), code)
}

func (e *OperationError) Error() string  { return e.Problem.Message }
func (e *OperationError) GetStatus() int { return e.Status }
func Failure(code string, status int) *OperationError {
	return &OperationError{Status: status, Problem: Problem{Code: code, Message: "The operation could not be completed."}}
}
func Neutral(err error, code string, status int) *OperationError {
	var problem *OperationError
	if errors.As(err, &problem) {
		return problem
	}
	return Failure(code, status)
}

type Protection struct {
	Reason  string `json:"reason"`
	OwnerID string `json:"ownerId,omitempty"`
}
type PruneItem struct {
	ID   string `json:"id"`
	Code string `json:"code" enum:"image.active-update-protected,image.busy,image.changed,image.in-use,image.invalid-archive,image.invalid-prune,image.invalid-reference,image.load-failed,image.not-found,image.prune-failed,image.pull-failed,image.remove-failed,image.reserved-reference,image.restore-point-protected,image.system-protected,image.tag-failed,image.usage-unavailable,registry.authentication-failed,registry.authentication-required,registry.credential-unavailable,registry.inline-credentials-not-allowed,registry.invalid-config,registry.persistence-failed,registry.rate-limited,registry.sync-failed,registry.unavailable,restore.deploy-failed,restore.image-mismatch,restore.in-use,restore.not-found,restore.shared-reference,restore.unavailable,update.permission-denied,update.schedule-owner-unset,update.agent-local-job-disabled,update.auto-excluded,update.invalid-policy,update.policy-changed,update.schedule-hub-owned,update.baseline-unavailable,update.check-unavailable,update.config-drift,update.deploy-failed,update.image-binding-unsupported,update.invalid-target,update.path-retired,update.persistence-failed,update.requires-hub-update,update.snapshot-unavailable,update.system-version-unknown,update.candidate-changed,update.target-changed,update.target-not-found,update.unstable,update.auto-restored,update.auto-restore-failed,update.auto-restore-unavailable,update.interrupted,update.candidate-failed,update.minimum-age,restore.files-changed,container.auto-remove"`
}

func (p *PullOptions) UnmarshalJSON(data []byte) error {
	type plain PullOptions
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return Failure("image.invalid-reference", 400)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return Failure("image.invalid-reference", 400)
	}
	*p = PullOptions(decoded)
	for key := range keys {
		p.InlineCredentialsProvided = p.InlineCredentialsProvided || InlineCredentialKey(key)
	}
	return nil
}
func (p PullOptions) Validate() error {
	if p.InlineCredentialsProvided || p.Auth != nil || p.Credentials != nil {
		return Failure("registry.inline-credentials-not-allowed", 400)
	}
	named, err := reference.ParseNormalizedNamed(strings.TrimSpace(p.ImageName))
	if err != nil {
		return Failure("image.invalid-reference", 400)
	}
	if p.Tag != "" {
		if _, ok := named.(reference.Canonical); ok {
			return Failure("image.invalid-reference", 400)
		}
		if tagged, ok := named.(reference.Tagged); ok && tagged.Tag() != p.Tag {
			return Failure("image.invalid-reference", 400)
		}
	}
	return nil
}

// InlineCredentialKey recognises legacy registry authentication alternatives.
func InlineCredentialKey(key string) bool {
	key = strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(key))
	switch key {
	case "auth", "credentials", "registryauth", "registrycredentials", "xregistryauth", "xregistryconfig", "username", "password", "token":
		return true
	}
	return false
}
