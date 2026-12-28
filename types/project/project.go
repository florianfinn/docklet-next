// Source: getarcaneapp/arcane/types/project/project.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; functional cut: removed GitOps and saved Git repositories; M14 container and host operation contracts; M16 bind mounts and backup completion; M17 history and preference codes in the shared reason catalogue; M18 live scheduling, policy and contract foundation; M21 destroy flags keep files when omitted. M21 #438: candidate scans and verified manifest binding. M24 recovery evidence, validation and reason contracts. M34 #547: definition variable and Compose name peers. #833: subfolder Compose base.

package project

import (
	"time"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	composetypes "github.com/compose-spec/compose-go/v2/types"

	"github.com/florianfinn/docklet-next/types/containerregistry"
	imagetypes "github.com/florianfinn/docklet-next/types/image"
)

// IncludeFile represents an included file within a project.
type IncludeFile struct {
	// Path is the absolute path to the include file.
	//
	// Required: true
	Path string `json:"path"`

	// RelativePath is the path to the include file relative to the project.
	//
	// Required: true
	RelativePath string `json:"relativePath"`

	// Content is the file content.
	//
	// Required: false
	Content string `json:"content,omitempty"`
}

// CreateProject is used to create a new project.
type CreateProject struct {
	// Name of the project.
	//
	// Required: true
	Name string `json:"name" binding:"required"`

	// ComposeContent is the Docker Compose file content.
	//
	// Required: true
	ComposeContent string `json:"composeContent" binding:"required"`

	// EnvContent is the environment file content.
	//
	// Required: false
	EnvContent *string `json:"envContent,omitempty"`

	// Tags are UI-managed tags to attach to the new project.
	//
	// Required: false
	Tags []string `json:"tags,omitempty"`

	// TagColors maps normalized UI-managed tag names to their display colors.
	//
	// Required: false
	TagColors map[string]TagColor `json:"tagColors,omitempty"`
}

// TagSource identifies where a project tag is managed.
type TagSource string

// TagColor identifies a supported project tag display color.
type TagColor string

const (
	// TagSourceUI identifies a tag association managed through Arcane.
	TagSourceUI TagSource = "ui"
	// TagSourceCompose identifies a tag association managed through Compose metadata.
	TagSourceCompose TagSource = "compose"

	// TagColorGray is the neutral gray tag color.
	TagColorGray TagColor = "gray"
	// TagColorPurple is the purple tag color.
	TagColorPurple TagColor = "purple"
	// TagColorBlue is the blue tag color.
	TagColorBlue TagColor = "blue"
	// TagColorGreen is the green tag color.
	TagColorGreen TagColor = "green"
	// TagColorYellow is the yellow tag color.
	TagColorYellow TagColor = "yellow"
	// TagColorOrange is the orange tag color.
	TagColorOrange TagColor = "orange"
	// TagColorRed is the red tag color.
	TagColorRed TagColor = "red"
	// TagColorPink is the pink tag color.
	TagColorPink TagColor = "pink"
)

// Tag is a normalized project tag and all of its effective sources.
type Tag struct {
	Name    string      `json:"name"`
	Color   TagColor    `json:"color"`
	Sources []TagSource `json:"sources"`
}

// TagOption is a reusable tag name and color returned by the tag catalog.
type TagOption struct {
	Name  string   `json:"name"`
	Color TagColor `json:"color"`
}

// Reference identifies a project by ID and name.
type Reference struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// UpdateTag mutates a UI-managed tag association.
type UpdateTag struct {
	Name     string   `json:"name"`
	Attached bool     `json:"attached"`
	Color    TagColor `json:"color,omitempty"`
}

// UpdateTagResponse is returned after a project tag mutation.
type UpdateTagResponse struct {
	Tags       []Tag   `json:"tags"`
	ActivityID *string `json:"activityId,omitempty"`
}

// UpdateProject is used to update a project.
type UpdateProject struct {
	// Name of the project.
	//
	// Required: false
	Name *string `json:"name,omitzero"`

	// ComposeContent is the Docker Compose file content.
	//
	// Required: false
	ComposeContent *string `json:"composeContent,omitzero"`

	// EnvContent is the environment file content.
	//
	// Required: false
	EnvContent *string `json:"envContent,omitzero"`

	// OverrideContent is the Docker Compose override file content merged on top of
	// the base compose file at deploy. Its tri-state controls the on-disk override:
	// nil leaves any existing override untouched (it still participates in
	// validation of a base-compose edit); a non-nil blank string deletes the
	// override file; a non-nil non-empty string writes it.
	//
	// Required: false
	OverrideContent *string `json:"overrideContent,omitzero"`
}

// DeployOptions configures project deploy behavior.
type DeployOptions struct {
	// PullPolicy overrides the image pull policy used during deploy.
	//
	// Required: false
	// "build" rebuilds every service with a build section and pulls base images (#817).
	PullPolicy string `json:"pullPolicy,omitempty" binding:"omitempty,oneof=missing always never build"`

	// ImageDriftAccepted confirms the drift shown for these services; a deploy recreating a
	// drifted service without its exact entry is refused with compose.image-drift.
	//
	// Required: false
	ImageDriftAccepted []ImageDriftAcceptance `json:"imageDriftAccepted,omitempty" maxItems:"32"`

	// DriftUnavailableAccepted echoes UpdateInfo.DriftUnavailable.Digest: the operator confirmed
	// deploying although the drift check could not be read. A changed digest refuses again.
	//
	// Required: false
	DriftUnavailableAccepted string `json:"driftUnavailableAccepted,omitempty" pattern:"^[a-f0-9]{64}$"`

	// ForceRecreate forces compose to recreate containers even when unchanged.
	//
	// Required: false
	ForceRecreate bool `json:"forceRecreate,omitempty"`

	// RemoveOrphans removes containers for services not defined in the compose file.
	//
	// Required: false
	RemoveOrphans bool `json:"removeOrphans,omitempty"`

	// RecreateVolumes allows compose to recreate volumes whose configuration
	// diverged from the compose file. The volume's data is lost.
	//
	// Required: false
	RecreateVolumes bool `json:"recreateVolumes,omitempty"`
}

// RuntimeService contains live container status information for a service.
type RuntimeService struct {
	// ContainerLabels carries runtime policy inputs for server-side update aggregation.
	ContainerLabels map[string]string `json:"-"`

	// ExitCode is server-side status evidence for a container known to have exited.
	ExitCode *int `json:"-"`

	// ImageID is the runtime image ID used to match image-level update checks.
	ImageID string `json:"-"`

	// ImageManifestDescriptor proves the container's platform for shared-index update checks.
	ImageManifestDescriptor *ocispec.Descriptor `json:"-"`

	// ImageIdentityMixed marks a collapsed entry whose replicas run different image IDs
	// or platforms; image-specific rebuild advice then does not apply (#736).
	ImageIdentityMixed bool `json:"-"`

	// Name is the service name from the compose file.
	//
	// Required: true
	Name string `json:"name"`

	// Image is the Docker image used by the service.
	//
	// Required: true
	Image string `json:"image"`

	// Status is the current status of the container (running, stopped, etc.).
	//
	// Required: true
	Status string `json:"status" enum:"created,running,paused,restarting,removing,exited,dead,stopped,unknown,not-created"`

	// ContainerID is the Docker container ID.
	//
	// Required: false
	ContainerID string `json:"containerId,omitempty"`

	// ContainerName is the Docker container name.
	//
	// Required: false
	ContainerName string `json:"containerName,omitempty"`

	// Ports is a list of port mappings for the container.
	//
	// Required: false
	Ports []string `json:"ports,omitempty"`

	// Health is the health status of the container.
	//
	// Required: false
	Health *string `json:"health,omitempty"`

	// IconLightURL is an optional light icon URL for dark themes.
	//
	// Required: false
	IconLightURL string `json:"iconLightUrl,omitempty"`

	// IconDarkURL is an optional dark icon URL for light themes.
	//
	// Required: false
	IconDarkURL string `json:"iconDarkUrl,omitempty"`

	// ServiceConfig is the configuration of the service from the compose file.
	//
	// Required: false
	ServiceConfig *composetypes.ServiceConfig `json:"serviceConfig,omitempty"`

	// RedeployDisabled indicates whether redeploy actions are disabled for this runtime service.
	//
	// Required: false
	RedeployDisabled bool `json:"redeployDisabled,omitempty"`
}

// ServiceUpdateInfo keeps version candidates separate for services sharing an image.
type ServiceUpdateInfo struct {
	ImageRef   string                 `json:"imageRef"`
	UpdateInfo *imagetypes.UpdateInfo `json:"updateInfo,omitempty"`
	// RunningImageRefs names the distinct references this service's containers run when they
	// drift from a variable-based definition Docklet cannot resolve (#816); sorted, at most 4.
	RunningImageRefs []string `json:"runningImageRefs,omitempty" maxItems:"4"`
	// RunningImageRefsTruncated reports more than 4 distinct running references.
	RunningImageRefsTruncated bool `json:"runningImageRefsTruncated,omitzero"`
	// RunningImageRefsDigest is the SHA-256 over the full sorted distinct running set, so a
	// truncated list can still be confirmed exactly.
	RunningImageRefsDigest string `json:"runningImageRefsDigest,omitempty" pattern:"^[a-f0-9]{64}$"`
	// DefinitionBuildHint reports, for a drifted service with a build section, that its
	// definition image is missing on the host, so a deploy may build it from source (#855).
	DefinitionBuildHint bool `json:"definitionBuildHint,omitzero"`
}

// ImageDriftAcceptance confirms deploying the definition image over the running references
// the operator was shown for one drifted service (#816).
type ImageDriftAcceptance struct {
	Service          string   `json:"service" minLength:"1" maxLength:"128"`
	RunningImageRefs []string `json:"runningImageRefs" minItems:"1" maxItems:"4"`
	// RunningImageRefsDigest, when present, must equal the full-set digest instead of the list.
	RunningImageRefsDigest string `json:"runningImageRefsDigest,omitempty" pattern:"^[a-f0-9]{64}$"`
}

// DriftUnavailable reports that the image drift check could not be read; Reason is
// compose-file, baseline or containers, File is stack-relative (compose-file only).
type DriftUnavailable struct {
	Reason string `json:"reason" enum:"compose-file,baseline,containers"`
	File   string `json:"file,omitempty" maxLength:"512"`
	Digest string `json:"digest" pattern:"^[a-f0-9]{64}$"`
}

// UpdateInfo contains aggregated image update status for a project.
type UpdateInfo struct {
	// PolicyCode reports optional policy bookkeeping separately from the successful observation.
	PolicyCode     imagetypes.ReasonCode        `json:"policyCode,omitempty" enum:"compose.env-attribution-unavailable,compose.drift-unavailable,compose.revision-conflict,compose.label-edit-unsupported,agent.unavailable,container.origin-locked,container.recreate-ambiguous,container.recreate-recovered,autoheal.interrupted,autoheal.limit-reached,autoheal.restart-failed,autoheal.restarted,backup.copy.insufficient-space,backup.copy.mount-failed,backup.copy.write-failed,deploy.point-unavailable,deploy.point-no-baseline,feature-disabled,history.invalid-range,history.sample-invalid,history.sample-too-large,history.unavailable,host.restarting,image.active-update-protected,image.busy,image.changed,image.in-use,image.invalid-archive,image.invalid-prune,image.invalid-reference,image.load-failed,image.not-found,image.prune-failed,image.pull-failed,image.remove-failed,image.reserved-reference,image.restore-point-protected,image.system-protected,image.tag-failed,image.usage-unavailable,job.skipped,preferences.invalid,preferences.no-user,preferences.too-large,preferences.unknown-section,registry.authentication-failed,registry.authentication-required,registry.credential-unavailable,registry.exists,registry.inline-credentials-not-allowed,registry.invalid-config,registry.not-found,registry.persistence-failed,registry.rate-limited,registry.sync-failed,registry.unavailable,restore.deploy-failed,restore.image-mismatch,restore.in-use,restore.not-found,restore.shared-reference,restore.unavailable,settings.invalid-time-zone,run.busy,run.cancelling,runtime.interrupted,runtime.outcome-unknown,runtime.parent-unresolved,runtime.target-changed,runtime.target-unavailable,runtime.invalid-acknowledgement,update.agent-local-job-disabled,update.auto-excluded,update.baseline-unavailable,update.check-unavailable,update.image-not-pulled,update.config-drift,update.deploy-failed,update.image-binding-unsupported,update.invalid-policy,update.invalid-target,update.path-retired,update.permission-denied,update.persistence-failed,update.policy-changed,update.requires-hub-update,update.schedule-hub-owned,update.schedule-owner-unset,update.service-coupled,update.snapshot-unavailable,update.system-version-unknown,update.candidate-changed,update.target-changed,update.target-not-found,volume.workspace-busy,vulnerability.agent-job-retired,vulnerability.busy,vulnerability.database-unavailable,vulnerability.dispatch-interrupted,vulnerability.dispatch-unknown,vulnerability.host-incompatible,vulnerability.host-offline,vulnerability.host-pending,vulnerability.image-not-found,vulnerability.image-removed,vulnerability.no-eligible-hosts,vulnerability.platform-unavailable,vulnerability.report-invalid,vulnerability.request-too-large,vulnerability.response-too-large,vulnerability.run-not-found,vulnerability.scan-cancelled,vulnerability.scan-failed,vulnerability.scan-interrupted,vulnerability.scan-timeout,vulnerability.scanner-unavailable,vulnerability.storage-full,candidate.deferred,candidate.unavailable,vulnerability.storage-unavailable,update.unstable,update.auto-restored,update.auto-restore-failed,update.auto-restore-unavailable,update.interrupted,update.candidate-failed,update.minimum-age,update.minimum-age-young,update.minimum-age-unknown,update.minimum-age-agent,restore.files-changed,container.auto-remove,compose.image-drift,deploy.rebuild-unsupported-agent,runtime.volume-busy"`
	ServiceUpdates map[string]ServiceUpdateInfo `json:"serviceUpdates,omitempty"`
	// DriftUnavailable is set when the drift check failed; deploys need its digest to proceed.
	DriftUnavailable *DriftUnavailable `json:"driftUnavailable,omitempty"`
	// Status is the aggregate update status for the project.
	//
	// Values: has_update | up_to_date | not_pulled | unknown | error
	// Required: true
	Status string `json:"status"`

	// HasUpdate indicates whether any project image has an available update.
	//
	// Required: true
	HasUpdate bool `json:"hasUpdate"`

	// ImageCount is the total number of unique checkable image references in the project.
	//
	// Required: true
	ImageCount int `json:"imageCount"`

	// CheckedImageCount is the number of project image references with persisted update-check results.
	//
	// Required: true
	CheckedImageCount int `json:"checkedImageCount"`

	// ImagesWithUpdates is the number of project image references with available updates.
	//
	// Required: true
	ImagesWithUpdates int `json:"imagesWithUpdates"`

	// ImagesNotPulled is the number of project image references not present locally.
	//
	// Required: true
	ImagesNotPulled int `json:"imagesNotPulled"`

	// ErrorCount is the number of project image references whose latest check failed.
	//
	// Required: true
	ErrorCount int `json:"errorCount"`

	// ErrorMessage is the first available error message from the latest project image checks.
	//
	// Required: false
	ErrorMessage *string `json:"errorMessage,omitempty"`

	// ImageRefs is the list of unique image references detected for the project.
	//
	// Required: false
	ImageRefs []string `json:"imageRefs,omitempty"`

	// UpdatedImageRefs is the subset of project image references with available updates.
	//
	// Required: false
	UpdatedImageRefs []string `json:"updatedImageRefs,omitempty"`

	// NotPulledImageRefs is the subset of project image references not present locally.
	//
	// Required: false
	NotPulledImageRefs []string `json:"notPulledImageRefs,omitempty"`

	// UpdateInfoByRef contains the latest persisted per-image update result keyed by image reference.
	//
	// Required: false
	UpdateInfoByRef map[string]imagetypes.UpdateInfo `json:"updateInfoByRef,omitempty"`

	// LastCheckedAt is the latest successful or failed image update check time for this project.
	//
	// Required: false
	LastCheckedAt *time.Time `json:"lastCheckedAt,omitempty"`
}

type DetailsOptions struct {
	IncludeComposeContent  bool
	IncludeEnvState        bool
	IncludeIncludeFiles    bool
	IncludeServiceConfigs  bool
	IncludeRuntimeServices bool
	IncludeUpdateInfo      bool
}

func AllDetails() DetailsOptions {
	return DetailsOptions{
		IncludeComposeContent:  true,
		IncludeEnvState:        true,
		IncludeIncludeFiles:    true,
		IncludeServiceConfigs:  true,
		IncludeRuntimeServices: true,
		IncludeUpdateInfo:      true,
	}
}

// CreateReponse is the response when a project is created.
type CreateReponse struct {
	// ID is the unique identifier of the project.
	//
	// Required: true
	ID string `json:"id"`

	// Name of the project.
	//
	// Required: true
	Name string `json:"name"`

	// DirName is the directory name where the project is stored.
	//
	// Required: false
	DirName string `json:"dirName,omitempty"`

	// RelativePath is the path to the project directory relative to the configured projects root.
	//
	// Required: false
	RelativePath string `json:"relativePath,omitempty"`

	// Path is the file path to the project.
	//
	// Required: true
	Path string `json:"path"`

	// Status is the current status of the project.
	//
	// Required: true
	Status string `json:"status"`

	// StatusReason provides additional information about the status.
	//
	// Required: false
	StatusReason *string `json:"statusReason,omitempty"`

	// ServiceCount is the total number of services in the project.
	//
	// Required: true
	ServiceCount int `json:"serviceCount"`

	// RunningCount is the number of running services in the project.
	//
	// Required: true
	RunningCount int `json:"runningCount"`
	//
	// IsArchived indicates whether the project is hidden from the default project list.
	//
	// Required: true
	IsArchived bool `json:"isArchived"`

	// ArchivedAt is the date and time when the project was archived.
	//
	// Required: false
	ArchivedAt *time.Time `json:"archivedAt,omitempty"`

	// CreatedAt is the date and time when the project was created.
	//
	// Required: true
	CreatedAt string `json:"createdAt"`

	// UpdatedAt is the date and time when the project was last updated.
	//
	// Required: true
	UpdatedAt string `json:"updatedAt"`

	// ActivityID is the activity created by the project action.
	//
	// Required: false
	ActivityID *string `json:"activityId,omitempty"`

	// Tags are the effective UI and Compose tags for the project.
	Tags []Tag `json:"tags"`
}

// ConfigurationError describes a filesystem-level configuration problem that
// prevents Arcane from fully using a project.
type ConfigurationError struct {
	// Code identifies the configuration problem.
	//
	// Required: true
	Code string `json:"code"`

	// Path is the offending file path.
	//
	// Required: true
	Path string `json:"path"`

	// UID is the effective user id of the Arcane runtime.
	//
	// Required: true
	UID int `json:"uid"`

	// GID is the effective group id of the Arcane runtime.
	//
	// Required: true
	GID int `json:"gid"`

	// BlocksOperations indicates whether the problem prevents project operations.
	//
	// Required: true
	BlocksOperations bool `json:"blocksOperations"`
}

// ComposeProjectHint records the differing name observed at the selected base directory.
type ComposeProjectHint struct {
	Observed string `json:"observed" maxLength:"128" pattern:"^[a-z0-9][a-z0-9_-]*$"`
	Stored   string `json:"stored" maxLength:"128" pattern:"^[a-z0-9][a-z0-9_-]*$"`
}

// Details contains detailed information about a project.
type Details struct {
	DefinitionHint   string `json:"definitionHint,omitempty" enum:"definition-invalid"`
	DefinitionReason string `json:"definitionReason,omitempty" enum:"compose.identity-unreadable,compose.selection-unsupported,compose.env-file-missing,compose.variable-missing,compose.env-label-invalid,compose.env-label-conflict"`
	DefinitionFile   string `json:"definitionFile,omitempty" maxLength:"255"`
	// DefinitionVariable names a missing required variable; never its value or message.
	DefinitionVariable string `json:"definitionVariable,omitempty" maxLength:"128" pattern:"^[A-Za-z_][A-Za-z0-9_]*$"`
	// ComposeNamePeers lists other stacks with the same effective Compose name (a warning only).
	ComposeNamePeers []string `json:"composeNamePeers,omitempty" maxItems:"16"`
	// ComposeProjectName is the recorded effective Compose label, falling back
	// to the normalized stored name for legacy rows. It is not execution authority.
	//
	// Required: false
	ComposeProjectName string `json:"composeProjectName,omitempty"`

	// ComposeProjectHint is an observation for the selected base directory of a stack root.
	ComposeProjectHint *ComposeProjectHint `json:"composeProjectHint,omitempty"`

	// Tags are the effective UI and Compose tags for the project.
	Tags []Tag `json:"tags"`

	// StatusReason provides additional information about the status.
	//
	// Required: false
	StatusReason *string `json:"statusReason,omitempty"`

	// ActivityID is the activity created by the project action.
	//
	// Required: false
	ActivityID *string `json:"activityId,omitempty"`
	//	//
	// UpdateInfo contains aggregated image update status for the project.
	//
	// Required: false
	UpdateInfo *UpdateInfo `json:"updateInfo,omitempty"`

	// ArchivedAt is the date and time when the project was archived.
	//
	// Required: false
	ArchivedAt *time.Time `json:"archivedAt,omitempty"`

	// Status is the current status of the project.
	//
	// Required: true
	Status string `json:"status"`

	// DirName is the directory name where the project is stored.
	//
	// Required: false
	DirName string `json:"dirName,omitempty"`

	// ComposeContent is the Docker Compose file content.
	//
	// Required: false
	ComposeContent string `json:"composeContent,omitempty"`

	// ComposeFileName is the base compose file's path relative to the stack
	// root: a bare name, or a subfolder path when COMPOSE_FILE selects one.
	//
	// Required: false
	ComposeFileName string `json:"composeFileName,omitempty"`

	// ComposeFiles is the ordered project-relative list of compose files selected
	// by a COMPOSE_FILE entry in the project's .env. It is populated only when
	// COMPOSE_FILE selects more than one file; otherwise it is empty and
	// ComposeFileName is authoritative.
	//
	// Required: false
	ComposeFiles []string `json:"composeFiles,omitempty"`

	// EnvContent is the environment file content.
	//
	// Required: false
	EnvContent string `json:"envContent,omitempty"`

	// OverrideContent is the Docker Compose override file content, when present.
	//
	// Required: false
	OverrideContent string `json:"overrideContent,omitempty"`

	// OverrideFileName is the detected compose override file name, when present.
	//
	// Required: false
	OverrideFileName string `json:"overrideFileName,omitempty"`

	// Name of the project.
	//
	// Required: true
	Name string `json:"name"`
	//
	// IconLightURL is the optional light stack icon URL for dark themes.
	//
	// Required: false
	IconLightURL string `json:"iconLightUrl,omitempty"`

	// RelativePath is the path to the project directory relative to the configured projects root.
	//
	// Required: false
	RelativePath string `json:"relativePath,omitempty"`
	// ID is the unique identifier of the project.
	//
	// Required: true
	ID string `json:"id"`

	// IconDarkURL is the optional dark stack icon URL for light themes.
	//
	// Required: false
	IconDarkURL string `json:"iconDarkUrl,omitempty"`

	// Path is the file path to the project.
	//
	// Required: true
	Path string `json:"path"`

	// UpdatedAt is the date and time when the project was last updated.
	//
	// Required: true
	UpdatedAt string `json:"updatedAt"`

	// CreatedAt is the date and time when the project was created.
	//
	// Required: true
	CreatedAt string `json:"createdAt"`

	// RuntimeServices contains live container status information for each service.
	//
	// Required: false
	RuntimeServices []RuntimeService `json:"runtimeServices,omitempty"`

	// Services is a list of services defined in the Docker Compose file.
	//
	// Required: false
	Services []composetypes.ServiceConfig `json:"services,omitempty"`

	// URLs are optional custom stack URLs from compose metadata.
	//
	// Required: false
	URLs []string `json:"urls,omitempty"`

	// IncludeFiles is a list of included files in the project.
	//
	// Required: false
	IncludeFiles []IncludeFile `json:"includeFiles,omitempty"`

	// RunningCount is the number of running services in the project.
	//
	// Required: true
	RunningCount int `json:"runningCount"`

	// ServiceCount is the total number of services in the project.
	//
	// Required: true
	ServiceCount int `json:"serviceCount"`

	// IsDiscovered indicates whether this row was derived from runtime Compose labels instead of an Arcane project record.
	//
	// Required: false
	IsDiscovered bool `json:"isDiscovered,omitempty"`

	// IsArchived indicates whether the project is hidden from the default project list.
	//
	// Required: true
	IsArchived bool `json:"isArchived"`

	// HasBuildDirective indicates whether any Compose service defines a build directive.
	//
	// Required: false
	HasBuildDirective bool `json:"hasBuildDirective,omitempty"`

	// BuildServices names the Compose services with a build directive, sorted; the
	// project detail read sets it (#817), list rows leave it out.
	//
	// Required: false
	BuildServices []string `json:"buildServices,omitempty" maxItems:"64"`

	// RedeployDisabled indicates whether redeploy actions are disabled for this project.
	//
	// Required: false
	RedeployDisabled bool `json:"redeployDisabled,omitempty"`

	// ConfigurationError reports a filesystem-level configuration problem detected for this project.
	//
	// Required: false
	ConfigurationError *ConfigurationError `json:"configurationError,omitempty"`
}

// Destroy is used to destroy a project.
type Destroy struct {
	// RemoveFiles removes the project files only when explicitly true. When false or omitted,
	// a project stored under the projects directory has its files renamed to a hidden
	// .arcane-trash-* directory so filesystem discovery does not re-import them.
	//
	// Required: false
	RemoveFiles *bool `json:"removeFiles,omitempty"`

	// RemoveVolumes indicates if project volumes should be removed.
	//
	// Required: false
	RemoveVolumes bool `json:"removeVolumes,omitempty"`
}

// Flags resolves a destroy request; a missing body or field keeps files and volumes.
func (d *Destroy) Flags() (removeFiles, removeVolumes bool) {
	if d == nil {
		return false, false
	}
	return d.RemoveFiles != nil && *d.RemoveFiles, d.RemoveVolumes
}

// StatusCounts contains counts of projects by status.
type StatusCounts struct {
	// RunningProjects is the number of running projects.
	//
	// Required: true
	RunningProjects int `json:"runningProjects"`

	// StoppedProjects is the number of stopped projects.
	//
	// Required: true
	StoppedProjects int `json:"stoppedProjects"`

	// TotalProjects is the total number of projects.
	//
	// Required: true
	TotalProjects int `json:"totalProjects"`

	// ArchivedProjects is the number of archived projects.
	//
	// Required: true
	ArchivedProjects int `json:"archivedProjects"`
}

// ImagePullRequest is used to pull images for a project.
type ImagePullRequest struct {
	// Credentials is a list of container registry credentials for pulling images.
	//
	// Required: false
	Credentials []containerregistry.Credential `json:"credentials,omitempty"`
}

// WithoutRebuildAdvice returns a copy without vulnerability-derived rebuild advice
// for callers lacking vulnerabilities:read; the receiver is never modified.
func (u *UpdateInfo) WithoutRebuildAdvice() *UpdateInfo {
	if u == nil {
		return nil
	}
	copied := *u
	if u.ServiceUpdates != nil {
		copied.ServiceUpdates = make(map[string]ServiceUpdateInfo, len(u.ServiceUpdates))
		for name, entry := range u.ServiceUpdates {
			if entry.UpdateInfo != nil && entry.UpdateInfo.RebuildAdvice != nil {
				info := *entry.UpdateInfo
				info.RebuildAdvice = nil
				entry.UpdateInfo = &info
			}
			copied.ServiceUpdates[name] = entry
		}
	}
	if u.UpdateInfoByRef != nil {
		copied.UpdateInfoByRef = make(map[string]imagetypes.UpdateInfo, len(u.UpdateInfoByRef))
		for ref, info := range u.UpdateInfoByRef {
			info.RebuildAdvice = nil
			copied.UpdateInfoByRef[ref] = info
		}
	}
	return &copied
}
