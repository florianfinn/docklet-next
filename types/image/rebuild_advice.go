// Source: docklet-next/issues/736
// Revision: 2c982038d3673a0ceb21b3c13e30d0ecdb61f769
// Retrieved: 2026-12-01
// License: Apache-2.0
// Deviations: Original rebuild recommendation for local images (contract 29).

package image

import "time"

// RebuildAdvice recommends rebuilding a local image whose latest completed scan has
// fixable High/Critical or KEV-listed findings. It is never an update and admits no
// update, pull or patch action; agents below contract 29 omit it.
type RebuildAdvice struct {
	ImageID string `json:"imageId"`
	// FindingCount counts the qualifying findings that are not ignored.
	FindingCount    int        `json:"findingCount" minimum:"1"`
	HighestSeverity string     `json:"highestSeverity" enum:"CRITICAL,HIGH,MEDIUM,LOW,UNKNOWN"`
	KnownExploited  bool       `json:"knownExploited"`
	ScannedAt       time.Time  `json:"scannedAt"`
	ImageCreated    *time.Time `json:"imageCreated,omitempty"`
	// Compose is attached only to container details.
	Compose *RebuildCompose `json:"compose,omitempty"`
}

// RebuildCompose names the Compose service behind a container. Source build carries
// the verified host directory of the Docklet project and the Compose and env files the
// container was created with, relative to it; image and external carry no path.
type RebuildCompose struct {
	Source      string   `json:"source" enum:"build,image,external"`
	Project     string   `json:"project"`
	Service     string   `json:"service"`
	ProjectPath string   `json:"projectPath,omitempty"`
	ConfigFiles []string `json:"configFiles,omitempty"`
	EnvFiles    []string `json:"envFiles,omitempty"`
}

const (
	RebuildComposeBuild    = "build"
	RebuildComposeImage    = "image"
	RebuildComposeExternal = "external"
)
