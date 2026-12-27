// Source: getarcaneapp/arcane/backend/internal/di/di.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; wire Compose update lifecycle and retire fleet cleanup; functional cut: removed upstream analytics heartbeat and APNS mobile push; functional cut: removed template catalogue; functional cut: removed federated credentials; functional cut: removed central variables and .env.global; functional cut: removed GitOps and saved Git repositories; functional cut: removed Swarm; functional cut: removed S3 backup destinations; functional cut: removed OIDC and passkeys; notification and Auto Heal contracts and delivery for #296.; hub-owned one-shot restart wiring; M14 shared shell registry provider; M17 runtime history and personal preferences; hub service widget module; M18 live scheduling, policy and contract foundation; M19 backend contracts and target identity integration; real stack import resolver; M20 removal of inbound webhooks and remote CLI, retaining hub commands and typed refusals; optional-module foundation (#472).; proxy contract foundation (#473/#474).

// Package di owns the backend's dependency-injection graph.
package di

import (
	"context"
	"github.com/florianfinn/docklet-next/backend/internal/modules"
	"github.com/florianfinn/docklet-next/backend/internal/proxy"

	"go.uber.org/fx"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/apikey"
	"github.com/florianfinn/docklet-next/backend/internal/appimages"
	"github.com/florianfinn/docklet-next/backend/internal/auth"
	"github.com/florianfinn/docklet-next/backend/internal/autoheal"
	"github.com/florianfinn/docklet-next/backend/internal/backup"
	"github.com/florianfinn/docklet-next/backend/internal/build"
	"github.com/florianfinn/docklet-next/backend/internal/container"
	"github.com/florianfinn/docklet-next/backend/internal/dashboard"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/diagnostics"
	"github.com/florianfinn/docklet-next/backend/internal/environment"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	"github.com/florianfinn/docklet-next/backend/internal/history"
	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/job"
	"github.com/florianfinn/docklet-next/backend/internal/kv"
	"github.com/florianfinn/docklet-next/backend/internal/network"
	"github.com/florianfinn/docklet-next/backend/internal/notification"
	"github.com/florianfinn/docklet-next/backend/internal/port"
	"github.com/florianfinn/docklet-next/backend/internal/project"
	"github.com/florianfinn/docklet-next/backend/internal/role"
	"github.com/florianfinn/docklet-next/backend/internal/session"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	"github.com/florianfinn/docklet-next/backend/internal/system"
	"github.com/florianfinn/docklet-next/backend/internal/updater"
	"github.com/florianfinn/docklet-next/backend/internal/upload"
	"github.com/florianfinn/docklet-next/backend/internal/user"
	"github.com/florianfinn/docklet-next/backend/internal/volume"
	"github.com/florianfinn/docklet-next/backend/internal/vulnerability"
	"github.com/florianfinn/docklet-next/backend/internal/widget"
	activitylib "github.com/florianfinn/docklet-next/backend/pkg/libarcane/activity"
	"github.com/florianfinn/docklet-next/backend/pkg/scheduler"
	"github.com/florianfinn/docklet-next/backend/resources"
)

// ActorOptions provides the durable Francis runtime and admission.
var ActorOptions = fx.Options(
	fx.Provide(provideActorRuntimeInternal, provideRunCoordinatorInternal),
	fx.Provide(provideAdmissionGateInternal),
	fx.Provide(provideTunnelRegistryInternal),
)

// RuntimeOptions constructs the sole process-owned runtime graph.
var RuntimeOptions = fx.Options(fx.Provide(provideRuntimeInternal))

// ServiceOptions constructs services once and injects them into route modules.
var ServiceOptions = fx.Options(
	fx.Invoke(wireImageSafety),
	fx.Invoke(wireSelfUpdates),
	fx.Invoke(wireNotifications),
	fx.Invoke(wireHistory),
	fx.Invoke(func(projects *project.ProjectService, volumes *volume.VolumeService) {
		projects.SetRenameVolumes(volumes)
	}),
	fx.Invoke(func(systems *system.SystemService, runtime *activity.RuntimeService, volumes *volume.VolumeService) {
		systems.SetContainerGuard(func(ctx context.Context, id string, labels map[string]string) (bool, error) {
			if held, err := runtime.HeldForPrune(ctx, id, labels); held || err != nil {
				return held, err
			}
			return volumes.StoppedByBackup(ctx, id)
		})
	}),
	RuntimeOptions,
	fx.Supply(
		resources.FS,
	),
	fx.Provide(
		fx.Annotate(activity.NewActivityService, fx.As(fx.Self()), fx.As(new(activitylib.Service))),
		event.NewEventService,
		job.NewJobService,
		role.NewRoleService,
		apikey.NewApiKeyService,
		func(db *database.DB, roles *role.RoleService) *user.UserService {
			return user.NewUserService(db, roles, session.RevokeAllUserSessionsExceptInDB)
		},
		kv.NewKVService,
		appimages.NewApplicationImagesService,
		session.NewSessionService,
		provideRestartEnvironmentService,
		provideShellSessions,
		notification.NewNotificationService,
		vulnerability.NewVulnerabilityService,
		imageupdate.NewImageUpdateService,
		image.NewImageService,
		build.NewBuildService,
		container.NewContainerService,
		dashboard.NewDashboardService,
		history.NewProducer,
		history.NewService,
		widget.NewService,
		network.NewNetworkService,
		port.NewPortService,
		system.NewSystemService,
		diagnostics.NewDiagnosticsService,
		backup.NewRecoveryKeyStore,
		upload.NewUploadService,
		auth.NewAuthService,
		fx.Annotate(provideSettingsServiceInternal, fx.OnStop(func(ctx context.Context, service *settings.SettingsService) error { return service.Stop(ctx) })),
		fx.Annotate(volume.NewVolumeService, fx.OnStop(func(ctx context.Context, service *volume.VolumeService) { service.CleanupHelperContainers(ctx) })),
	),
	// These providers bind config values, callbacks, or managed resource lifetimes.
	fx.Provide(
		provideDockerClientServiceInternal,
		provideProjectServiceInternal,
		provideBackupEngineInternal,
		provideVersionServiceInternal,
		provideContainerRegistryServiceInternal,
		provideUpdaterServiceInternal,
		provideAuthMiddlewareInternal,
	),
	fx.Provide(
		event.New,
		role.New,
		apikey.New,
		job.New,
		environment.New,
		image.New,
		container.New,
		dashboard.New,
		history.New,
		widget.New,
		provideStackImportModuleInternal,
		system.New,
		volume.New,
		updater.New,
		notification.New,
		autoheal.New,
		vulnerability.New,
		project.New,
		upload.New,
		provideActivityModuleInternal,
		provideImageUpdateModuleInternal,
		provideSettingsModuleInternal,
		modules.New,
		proxy.NewModule,
		provideContainerRegistryModuleInternal,
		provideAuthModuleInternal,
		provideUserModuleInternal,
	),
)

// JobOptions provides every scheduler job. Registration and settings callbacks
// remain bootstrap concerns because their ordering is application-specific.
var JobOptions = fx.Options(
	fx.Provide(
		scheduler.NewDockerClientRefreshJob,
		scheduler.NewEventCleanupJob,
		scheduler.NewPruningVolumeHelperJob,
		scheduler.NewExpiredSessionsCleanupJob,
		scheduler.NewScheduledPruneJob,
		provideFilesystemWatcherJobInternal,
		scheduler.NewVulnerabilityScanJob,
		scheduler.NewVulnerabilityRiskJob,
		scheduler.NewAutoPatchJob,
		provideAutoHealJobInternal,
		scheduler.NewActivitySweepJob,
		scheduler.NewUploadSessionsCleanupJob,
	),
)
