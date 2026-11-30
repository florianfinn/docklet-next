// Source: getarcaneapp/arcane/backend/internal/imageupdate/model.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace

package imageupdate

import (
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate/children/identity"
	"strings"
	"time"

	"github.com/florianfinn/docklet-next/types/image"
	"github.com/samber/mo"

	"github.com/florianfinn/docklet-next/backend/internal/database"
)

type ImageUpdateRecord struct {
	database.BaseModel

	ProjectID   string `json:"projectId,omitempty" gorm:"column:project_id;not null;default:'';index"`
	ServiceName string `json:"serviceName,omitempty" gorm:"column:service_name;not null;default:''"`
	PolicyKey   string `json:"-" gorm:"column:policy_key;not null;default:''"`

	ContainerID string `json:"containerId,omitempty" gorm:"column:container_id;not null;default:'';index"`
	ImageID     string `json:"imageId,omitempty" gorm:"column:image_id;not null;default:'';index"`

	CheckTime        time.Time `json:"checkTime" gorm:"column:check_time"`
	LatestVersion    *string   `json:"latestVersion,omitempty" gorm:"column:latest_version"`
	CurrentDigest    *string   `json:"currentDigest,omitempty" gorm:"column:current_digest"`
	LatestDigest     *string   `json:"latestDigest,omitempty" gorm:"column:latest_digest"`
	LastError        *string   `json:"lastError,omitempty" gorm:"column:last_error"`
	AuthMethod       *string   `json:"authMethod,omitempty" gorm:"column:auth_method"`
	AuthUsername     *string   `json:"-" gorm:"column:auth_username"`
	AuthRegistry     *string   `json:"authRegistry,omitempty" gorm:"column:auth_registry"`
	ID               string    `json:"id" gorm:"primaryKey;type:text"`
	Repository       string    `json:"repository"`
	Tag              string    `json:"tag"`
	UpdateType       string    `json:"updateType" gorm:"column:update_type"`
	CurrentVersion   string    `json:"currentVersion" gorm:"column:current_version"`
	ResponseTimeMs   int       `json:"responseTimeMs" gorm:"column:response_time_ms"`
	HasUpdate        bool      `json:"hasUpdate" gorm:"column:has_update"`
	UsedCredential   bool      `json:"usedCredential,omitempty" gorm:"column:used_credential"`
	NotificationSent bool      `json:"notificationSent" gorm:"column:notification_sent;default:false"`
	Platform         *string   `json:"platform,omitempty"`
	// Image config build times of the running image and the candidate.
	CurrentCreated *time.Time `json:"currentCreated,omitempty" gorm:"column:current_created"`
	LatestCreated  *time.Time `json:"latestCreated,omitempty" gorm:"column:latest_created"`
	LatestManifest *string    `json:"latestManifest,omitempty" gorm:"column:latest_manifest"`
}

func (i *ImageUpdateRecord) TableName() string {
	return "image_updates"
}

type ImageUpdate struct {
	HasUpdate      bool   `json:"hasUpdate"`
	UpdateType     string `json:"updateType"`
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion,omitempty"`
	CheckTime      string `json:"checkTime"`
}

const (
	UpdateTypeDigest    = "digest"
	UpdateTypeTag       = "tag"
	UpdateTypeLocal     = "local"
	UpdateTypeNotPulled = "not_pulled"
)

func (i *ImageUpdateRecord) NeedsUpdate() bool {
	return i.UpdateInfo().HasUpdate
}

func (i *ImageUpdateRecord) IsDigestUpdate() bool {
	return i.UpdateType == UpdateTypeDigest
}

func (i *ImageUpdateRecord) IsTagUpdate() bool {
	return i.UpdateType == UpdateTypeTag
}

// UpdateInfo returns the public status of this check.
func (i *ImageUpdateRecord) UpdateInfo() *image.UpdateInfo {
	out := &image.UpdateInfo{
		Platform:       mo.PointerToOption(i.Platform).OrEmpty(),
		ImageRef:       i.Repository + ":" + i.Tag,
		HasUpdate:      i.HasUpdate,
		UpdateType:     i.UpdateType,
		CurrentVersion: i.CurrentVersion,
		LatestVersion:  mo.PointerToOption(i.LatestVersion).OrEmpty(),
		CurrentDigest:  mo.PointerToOption(i.CurrentDigest).OrEmpty(),
		LatestDigest:   mo.PointerToOption(i.LatestDigest).OrEmpty(),
		CheckTime:      i.CheckTime,
		ResponseTimeMs: i.ResponseTimeMs,
		Error:          mo.PointerToOption(i.LastError).OrEmpty(),
		AuthMethod:     mo.PointerToOption(i.AuthMethod).OrEmpty(),
		AuthUsername:   mo.PointerToOption(i.AuthUsername).OrEmpty(),
		AuthRegistry:   mo.PointerToOption(i.AuthRegistry).OrEmpty(),
		UsedCredential: i.UsedCredential,
		CurrentCreated: i.CurrentCreated,
		LatestCreated:  i.LatestCreated,
		LatestManifest: mo.PointerToOption(i.LatestManifest).OrEmpty(),
	}
	if n, err := identity.DecodeObservation(out.Platform, out.CurrentDigest, out.LatestDigest); err == nil {
		out.Platform = n.Platform()
		if n.SharedIndex() {
			out.ObservedPlatform = out.Platform
		}
	} else {
		out.Platform = ""
		out.LatestManifest = ""
		current, _ := identity.ParseTopLevel(out.CurrentDigest)
		latest, _ := identity.ParseTopLevel(out.LatestDigest)
		out.CurrentDigest = current.String()
		out.LatestDigest = latest.String()
	}
	image.ProjectUpdate(out)
	return out
}

// LegacyPullDigest carries only validated T for informational version readers.
// A native observation's key can be a config digest, so it is never a pull ref.
func (i *ImageUpdateRecord) LegacyPullDigest() *string {
	if i.LatestDigest == nil || i.Platform != nil && strings.HasPrefix(*i.Platform, "native-v1:") {
		return nil
	}
	top, err := identity.ParseTopLevel(*i.LatestDigest)
	if err != nil {
		return nil
	}
	return new(top.String())
}
