// Source: docklet-next/docs/design/images-updates.md
// Revision: 361c54cb8d087b7d531ff8bb4dd1acae82f5f534
// Retrieved: 2026-10-24
// License: Apache-2.0
// Deviations: Original PR1 image and registry safety implementation for issue #229.

package di

import (
	"cmp"
	"strings"

	"github.com/florianfinn/docklet-next/backend/internal/config"
	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	"github.com/florianfinn/docklet-next/backend/internal/system"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/rustic"
	"github.com/florianfinn/docklet-next/backend/pkg/libarcane/volumehelper"
	"github.com/florianfinn/docklet-next/backend/pkg/scheduler/runs"
)

func wireImageSafety(images *image.ImageService, sys *system.SystemService, gate *runs.Admission, cfg *config.Config, settings *settings.SettingsService) {
	images.SetImageAdmission(gate, systemImages(cfg, settings))
	sys.SetImageGuard(images.ImageGuard())
}

// systemImages names the images that Docklet itself runs. No prune removes them, also between two runs.
func systemImages(cfg *config.Config, settings *settings.SettingsService) func() []string {
	return func() []string {
		agent, _ := config.AgentImageReference(cfg.AgentImage)
		return []string{agent, volumehelper.ToolsImage(settings.GetSettingsConfig().ToolsImage.Value),
			cmp.Or(strings.TrimSpace(cfg.BackupEngineImage), rustic.DefaultImage)}
	}
}
