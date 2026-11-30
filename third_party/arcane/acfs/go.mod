// Source: getarcaneapp/kit/acfs/go.mod
// Revision: 5abe520b6ee943c939de1bcc09b560138c2973b6
// Retrieved: 2026-11-29
// License: BSD-3-Clause
// Deviations: Local module identity go.getarcane.app/acfs with the adopted Kit
// (go.getarcane.app/kit) and relative local helper replacements; functional cut: module tidy.

module go.getarcane.app/acfs

go 1.27

require (
	go.getarcane.app/kit v0.1.0
	golang.org/x/sys v0.50.0
)

replace (
	go.getarcane.app/builds => ../builds
	go.getarcane.app/docker => ../docker
	go.getarcane.app/docker/compat => ../docker/compat
	go.getarcane.app/docker/convert => ../docker/convert
	go.getarcane.app/kit => ../kit
	go.getarcane.app/streams => ../streams
	go.getarcane.app/sys/cgroup => ../sys/cgroup
	go.getarcane.app/sys/crypto => ../sys/crypto
	go.getarcane.app/updater => ../updater
)
