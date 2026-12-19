// Source: docklet-next/docs/design/runtime-control.md
// Revision: f0447218f504f481d9e941df04bb6a19716ed6d7203060744204c44c3cc7cda8
// Retrieved: 2026-10-20
// License: Apache-2.0
// Deviations: Manager-authenticated executor registration and fresh target metadata. M60 #841: stable version defaults, explicit automatic version eligibility and regression evidence. M63 #871: preparation progress key. M64 #533: unparented-container warning and echo.

package activity

import (
	"github.com/florianfinn/docklet-next/types/container"
	"github.com/florianfinn/docklet-next/types/image"
	"github.com/florianfinn/docklet-next/types/updater"
)

// RuntimeRegistration is constructed from the hub's persisted instance and host
// registration. Possession of these public identifiers grants no authority.
type RuntimeRegistration struct {
	ManagerID      string `json:"managerId"`
	RegistrationID string `json:"registrationId"`
}

type RuntimeTargetRequest struct {
	// Scheduled requests filter default version changes on the executor at selection.
	Scheduled bool `json:"scheduled,omitempty"`
	// PreparationKey names the preflight progress record; sent only to executors at contract 34 or later.
	PreparationKey string `json:"preparationKey,omitempty" format:"uuid"`

	AcknowledgedUncertainty string                    `json:"acknowledgedUncertainty,omitempty"`
	Lifecycle               *updater.LifecycleRequest `json:"lifecycle,omitempty"`
	Registration            RuntimeExecutorIdentity   `json:"registration"`
	Target                  RuntimeTarget             `json:"target"`
}

type RuntimeTargetMetadata struct {
	PeerOverrides *image.RuntimePeerOverrides `json:"peerOverrides,omitempty"`
	// Parent is the fresh confirmable warning for a container no readable stack owns;
	// Unparented echoes an equal acknowledgement. Both only for hub contract 35 or later.
	Parent              *image.RuntimeParentWarning `json:"parent,omitempty"`
	Unparented          *RuntimeUnparented          `json:"unparented,omitempty"`
	Origin              *container.OriginFields     `json:"origin,omitempty"`
	ComposeProjectLabel bool                        `json:"composeProjectLabel,omitempty"`
	Protected           bool                        `json:"protected,omitempty"`
	Lifecycle           *updater.LifecycleIntent    `json:"lifecycle,omitempty"`
	Target              RuntimeTarget               `json:"target"`
	ComposeManaged      bool                        `json:"composeManaged"`
}

// RuntimeUnparented names the Compose project of an acknowledged unparented container.
type RuntimeUnparented struct {
	Project string `json:"project" minLength:"1" maxLength:"128"`
	Reason  string `json:"reason" enum:"compose.project-external,compose.owner-unreadable"`
}
