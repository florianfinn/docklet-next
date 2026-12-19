// Source: docklet-next/issues/880
// Revision: a14e64e7a57b685b29de0a2d91051f0e109628ae
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 image edit path and byte preservation tests.

package update

import (
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/stretchr/testify/require"
	updatertypes "go.getarcane.app/updater/types"
)

func TestImageEditPreservesUnrelatedYAMLBytes(t *testing.T) {
	const source = "\ufeff# old reference app:1.2.0\r\n" +
		"x-defaults: &common {restart: unless-stopped}\r\n" +
		"x-meta: &metadata {example.label: value}\r\n" +
		"x-image: &side_image app:1.2.0\r\n" +
		"\r\nservices:\r\n" +
		"  app: &app\r\n" +
		"    &image_key image: 'app:1.2.0'  # keep\r\n" +
		"    labels: {<<: *metadata, another: value}\r\n" +
		"  flow: {image: app:1.2.0, labels: *metadata}\r\n" +
		"  unused: {<<: *common, image: *side_image}\r\n"
	expected := strings.NewReplacer(
		"'app:1.2.0'  # keep", "'app:1.25.0'  # keep",
		"{image: app:1.2.0, labels", "{image: app:2.0, labels",
	).Replace(source)
	effective := &types.Project{Services: types.Services{"app": {Image: "app:1.2.0"}, "flow": {Image: "app:1.2.0"}}}
	result, names, err := PrepareProjectServiceImages([]byte(source), effective, map[string]updatertypes.ServiceImageChange{
		"app":  {ExpectedRef: "app:1.2.0", TargetRef: "app:1.25.0"},
		"flow": {ExpectedRef: "app:1.2.0", TargetRef: "app:2.0"},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"app", "flow"}, names)
	require.Equal(t, expected, string(result))
}

func TestImageEditRefusesSharedPath(t *testing.T) {
	const (
		image        = "services: {app: {image: app:1.2.0}}\n"
		aliasMapping = "alias to an enclosing mapping"
		aliasImage   = "image referenced by an alias"
		aliasedPath  = "aliased image path"
		merge        = "path containing a YAML merge"
		key          = "explicit scalar keys on the image path"
	)
	cases := []struct{ name, source, detail string }{
		{"image-alias", "x-image: &img app:1.2.0\nservices: {app: {image: *img}}\n", "aliased image"},
		{"image-anchor", "services: {app: {image: &img app:1.2.0}}\n", "anchored image"},
		{"service-value-alias", "x-app: &app {image: app:1.2.0}\nservices: {app: *app}\n", aliasedPath},
		{"services-value-alias", "x-services: &services {app: {image: app:1.2.0}}\nservices: *services\n", aliasedPath},
		{"service-incoming-alias", "services: {app: &app {image: app:1.2.0}}\nx-app: *app\n", aliasMapping},
		{"services-incoming-alias", "services: &services {app: {image: app:1.2.0}}\nx-services: *services\n", aliasMapping},
		{"root-incoming-alias", "&root\n" + image + "x-root: *root\n", aliasMapping},
		{"label-image-alias", "services: {app: {image: &img app:1.2.0, labels: {example.label: *img}}}\n", aliasImage},
		{"env-image-alias", "services: {app: {image: &img app:1.2.0, environment: {EXAMPLE: *img}}}\n", aliasImage},
		{"key-image-alias", "services: {app: {image: &img app:1.2.0}}\nx-map: {*img : value}\n", aliasImage},
		{"service-merge", "x-common: &common {restart: unless-stopped}\nservices: {app: {<<: *common, image: app:1.2.0}}\n", merge},
		{"services-merge", "x-common: &common {}\nservices: {<<: *common, app: {image: app:1.2.0}}\n", merge},
		{"root-merge", "x-common: &common {}\n<<: *common\n" + image, merge},
		{"image-from-merge", "x-common: &common {image: app:1.2.0}\nservices: {app: {<<: *common}}\n", merge},
		{"services-from-merge", "x-common: &common {services: {app: {image: app:1.2.0}}}\n<<: *common\n", merge},
		{"service-from-merge", "x-common: &common {app: {image: app:1.2.0}}\nservices: {<<: *common}\n", merge},
		{"alias-key", "x-image-key: &key image\nservices: {app: {*key : app:1.2.0}}\n", key},
		{"alias-services-key", "x-services-key: &key services\n*key : {app: {image: app:1.2.0}}\n", key},
		{"complex-service-key", "services: {app: {image: app:1.2.0, ? [image] : value}}\n", key},
	}
	effective := &types.Project{Services: types.Services{"app": {Image: "app:1.2.0"}}}
	changes := map[string]updatertypes.ServiceImageChange{"app": {ExpectedRef: "app:1.2.0", TargetRef: "app:1.3.0"}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			updated, _, err := PrepareProjectServiceImages([]byte(tc.source), effective, changes)
			require.Nil(t, updated)
			var refusal *ServiceSourceError
			require.ErrorAs(t, err, &refusal)
			require.Equal(t, "app", refusal.Service)
			require.Equal(t, "shared-image-anchor", refusal.Reason)
			require.ErrorContains(t, refusal, tc.detail)
		})
	}
}

func TestImageEditScratchReparseRejectsWrongSpan(t *testing.T) {
	source := []byte("services: {app: {image: app:1.2.0}, peer: {image: app:1.2.0}}\n")
	parsed, err := parseImageUpdateSource(source)
	require.NoError(t, err)
	app, err := parsed.imageNode("app")
	require.NoError(t, err)
	peer, err := parsed.imageNode("peer")
	require.NoError(t, err)

	// A valid edit at the peer's byte position would change the wrong service.
	edit, err := composeImageSourceEdit(source, peer, "app:1.3.0")
	require.NoError(t, err)
	edit.node = app
	result, err := applyImageEdits(source, parsed.root, []composeImageEdit{edit})
	require.ErrorContains(t, err, "did not preserve the expected Compose source model")
	require.Nil(t, result)
}
