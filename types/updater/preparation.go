// Source: docklet-next/docs/design/update-deploy-clarity.md
// Revision: 496a705acb6daa6dea70be7abf199511788f4f66
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 preparation progress of a pending stack update.

package updater

// Preparation states of one selected service while the update preflight runs.
const (
	PreparationWaiting  = "waiting"
	PreparationChecking = "checking"
	PreparationUpdate   = "update"
	PreparationCurrent  = "current"
	PreparationFailed   = "failed"
)

// PreparationMaxServices bounds the rows of one preparation record.
const PreparationMaxServices = 200

// PreparationService is one selected service's check state.
type PreparationService struct {
	Name  string `json:"name" maxLength:"128"`
	State string `json:"state" enum:"waiting,checking,update,current,failed"`
}

// UpdatePreparation is the advisory progress of a pending update's preflight.
// Unknown, expired and foreign keys all read as not available.
type UpdatePreparation struct {
	Available bool                 `json:"available"`
	Services  []PreparationService `json:"services" maxItems:"200"`
}
