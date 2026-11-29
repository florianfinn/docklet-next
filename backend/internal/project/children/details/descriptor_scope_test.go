// Source: docklet-next/issues/647
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original proof that rebuilt container summaries keep their platform.

package details

import (
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/database"
	imageService "github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	"github.com/florianfinn/docklet-next/backend/internal/testsqlite"
	project "github.com/florianfinn/docklet-next/types/project"
	"github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// ContainerUpdateInfo rebuilds container summaries from runtime services; the
// manifest descriptor must survive, or a proven container on the observed
// platform loses its shared-index result and another platform's would leak.
func TestContainerUpdateInfoKeepsDescriptorPlatform(t *testing.T) {
	db, err := gorm.Open(testsqlite.Dialector(t, ":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&imageupdate.ImageUpdateRecord{}))
	index := "sha256:" + strings.Repeat("d", 64)
	current, next := "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64)
	require.NoError(t, db.Create(&imageupdate.ImageUpdateRecord{ID: index, ImageID: index, Repository: "registry.example.com/app", Tag: "latest", CheckTime: time.Now().UTC(), CurrentDigest: &current, LatestDigest: &next, HasUpdate: true, Platform: new("native-v1:containerd:linux/amd64")}).Error)
	wrapped := &database.DB{DB: db}
	svc := New(wrapped, nil, imageService.NewImageService(wrapped, nil, nil, nil, nil, nil, nil, nil), nil)
	descriptor := func(arch string) *ocispec.Descriptor {
		return &ocispec.Descriptor{MediaType: ocispec.MediaTypeImageManifest, Digest: digest.Digest("sha256:" + strings.Repeat("e", 64)), Platform: &ocispec.Platform{OS: "linux", Architecture: arch}}
	}
	labels := map[string]string{"com.getarcaneapp.arcane.updater.strategy": "digest"}
	details := []project.Details{{RuntimeServices: []project.RuntimeService{
		{Name: "web", Image: "registry.example.com/app:latest", ContainerID: "web-1", ImageID: index, ContainerLabels: labels, ImageManifestDescriptor: descriptor("amd64")},
		{Name: "worker", Image: "registry.example.com/app:latest", ContainerID: "worker-1", ImageID: index, ContainerLabels: labels, ImageManifestDescriptor: descriptor("arm64")},
	}}}
	scoped := svc.ContainerUpdateInfo(t.Context(), details)
	require.NotNil(t, scoped["web-1"], "the proven amd64 container keeps its result")
	require.True(t, scoped["web-1"].HasUpdate)
	require.Nil(t, scoped["worker-1"], "the arm64 container gets no result")
}
