// Source: docklet-next/docs/design/core-adoption.md
// Revision: be847e36ab81fdf0cd6a7dad333046ddea990e71
// Retrieved: 2026-10-13
// License: Apache-2.0
// Deviations: Original issue #8 persistent-model registry. Durable run projection receipt model; M12 backup foundation; M15 application assignments; M17 history, stop-intent and service widget models; M19 named targets and persisted condition models; frozen release baseline without retired update-all jobs. M21 #438: candidate scans and verified manifest binding. M24 recovery evidence, validation and reason contracts. M25 frozen baseline hosts model. M27 proxy contract foundation (#473/#474). M30 frozen baseline runtime receipt model (#531).

package schema

import (
	"github.com/florianfinn/docklet-next/backend/internal/access"
	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/apikey"
	"github.com/florianfinn/docklet-next/backend/internal/autoheal"
	"github.com/florianfinn/docklet-next/backend/internal/backup"
	"github.com/florianfinn/docklet-next/backend/internal/backuptarget"
	"github.com/florianfinn/docklet-next/backend/internal/container"
	"github.com/florianfinn/docklet-next/backend/internal/environment"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	"github.com/florianfinn/docklet-next/backend/internal/history"
	"github.com/florianfinn/docklet-next/backend/internal/image/children/patch"
	"github.com/florianfinn/docklet-next/backend/internal/image/guard"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/kv"
	"github.com/florianfinn/docklet-next/backend/internal/notification"
	"github.com/florianfinn/docklet-next/backend/internal/notification/notificationoutbox"
	"github.com/florianfinn/docklet-next/backend/internal/project"
	"github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/internal/proxy"
	"github.com/florianfinn/docklet-next/backend/internal/registry"
	"github.com/florianfinn/docklet-next/backend/internal/role"
	"github.com/florianfinn/docklet-next/backend/internal/runtimeintent"
	"github.com/florianfinn/docklet-next/backend/internal/session"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	"github.com/florianfinn/docklet-next/backend/internal/system"
	"github.com/florianfinn/docklet-next/backend/internal/updater"
	updatepolicies "github.com/florianfinn/docklet-next/backend/internal/updater/children/policies"
	"github.com/florianfinn/docklet-next/backend/internal/user"
	"github.com/florianfinn/docklet-next/backend/internal/volume"
	volumebackup "github.com/florianfinn/docklet-next/backend/internal/volume/children/backup"
	"github.com/florianfinn/docklet-next/backend/internal/volume/children/backup/children/policies"
	"github.com/florianfinn/docklet-next/backend/internal/vulnerability"
	"github.com/florianfinn/docklet-next/backend/internal/vulnerability/children/candidates"
	"github.com/florianfinn/docklet-next/backend/internal/vulnerability/children/query"
	"github.com/florianfinn/docklet-next/backend/internal/widget"
	vulnerabilityDTO "github.com/florianfinn/docklet-next/types/vulnerability"
)

// Models includes the release baseline and models added by later forward migrations.
func Models() []any {
	models := BaselineModels()
	for i, model := range models {
		if _, frozen := model.(*baselineEnvironment); frozen {
			models[i] = &environment.Environment{}
		}
		if _, frozen := model.(*baselineRuntimeReceipt); frozen {
			models[i] = &activity.RuntimeReceipt{}
		}
		if _, frozen := model.(*baselineImageUpdateRecord); frozen {
			models[i] = &imageupdate.ImageUpdateRecord{}
		}
		if _, frozen := model.(*baselineStopIntent); frozen {
			models[i] = &runtimeintent.Row{}
		}
		if _, frozen := model.(*baselineVolumeBackup); frozen {
			models[i] = &volume.VolumeBackup{}
		}
		if _, frozen := model.(*baselineSystemBackupRun); frozen {
			models[i] = &system.SystemBackupRun{}
		}
		if _, frozen := model.(*baselineRecoveryConfig); frozen {
			models[i] = &backup.SystemBackupRecoveryConfig{}
		}
	}
	return append(append(append(models, candidates.Models()...), proxy.Models()...), &activity.RuntimeObservedRun{}, &updatepolicies.FailedCandidate{}, &updatepolicies.FirstSeen{})
}

// BaselineModels freezes the model list used to generate release migration 001.
// Add later models to Models, leaving this list and the baseline proof unchanged.
func BaselineModels() []any {
	retained := activity.Models()
	for i, model := range retained {
		if _, live := model.(*activity.RuntimeReceipt); live {
			retained[i] = &baselineRuntimeReceipt{}
		}
	}
	return append(append(append(retained, history.Models()...), widget.Models()...),
		&baselineStopIntent{},
		&apikey.ApiKey{}, &baselineRecoveryConfig{},
		&baselineEnvironment{}, &environment.AgentRestartRequest{}, &container.RecreateJournal{}, &container.PreviousImage{}, &container.OriginOverride{}, &event.Event{},
		&patch.ImagePatchRecord{}, &baselineImageUpdateRecord{},
		&kv.KVEntry{}, &notification.NotificationSettings{},
		&notificationoutbox.Row{}, &notificationoutbox.Availability{}, &autoheal.Restart{},
		&project.Project{}, &project.ProjectTag{}, &lifecycle.Baseline{}, &lifecycle.Point{}, &lifecycle.Run{},
		&registry.ContainerRegistry{}, &guard.Protection{},
		&role.Role{}, &role.UserRoleAssignment{}, &role.ApiKeyPermission{},
		&session.UserSession{}, &settings.SettingVariable{},
		&baselineSystemBackupRun{}, &system.SystemBackupPolicy{},
		&updater.AutoUpdateRecord{},
		&updatepolicies.Policy{}, &updatepolicies.Child{}, &updatepolicies.Candidate{}, &updatepolicies.Notice{},
		&user.User{}, &user.UserAvatar{}, &access.Assignment{},
		&baselineVolumeBackup{}, &policies.VolumeBackupPolicy{}, &volumebackup.RestoreRun{}, &backuptarget.Target{}, &backuptarget.Check{},
		&vulnerability.ScanNotification{}, &vulnerabilityDTO.ScanRun{}, &vulnerability.VulnerabilityScanRecord{}, &vulnerability.VulnerabilityReportRecord{},
		&vulnerability.VulnerabilityScanItem{}, &vulnerability.VulnerabilityThreatIntel{},
		&vulnerability.VulnerabilityIgnore{}, &query.VulnerabilityRiskSnapshot{},
	)
}
