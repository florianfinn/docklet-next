// Source: docklet-next/docs/design/update-check-install-fence.md
// Revision: 95b0dbebed25ba7e511a235baa15d2146f6dd6cf
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original test seam that lets the external connected test drive a real stack lifecycle (#824).

package project

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/florianfinn/docklet-next/backend/internal/activity"
	"github.com/florianfinn/docklet-next/backend/internal/database"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/event"
	"github.com/florianfinn/docklet-next/backend/internal/image"
	"github.com/florianfinn/docklet-next/backend/internal/imageupdate"
	registryService "github.com/florianfinn/docklet-next/backend/internal/registry"
	"github.com/florianfinn/docklet-next/backend/internal/settings"
	activityDTO "github.com/florianfinn/docklet-next/types/activity"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/google/go-containerregistry/pkg/name"
	registryServer "github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/stretchr/testify/require"
)

// ConnectedStack is a stack on the lifecycle fixture whose image tag lives in a
// real registry: the running image A is the tag's earlier content, the registry
// now serves B under the same tag.
type ConnectedStack struct {
	f                       *lifecycleFixture
	Reference, OldID, NewID string
	NewDigest               string
	gate                    *manifestGate
}

// manifestGate holds the next registry manifest lookup of the tag while armed.
type manifestGate struct {
	mu      sync.Mutex
	armed   bool
	held    chan struct{}
	release chan struct{}
}

// hold blocks the armed lookup after announcing it.
func (g *manifestGate) hold() {
	g.mu.Lock()
	hold := g.armed
	g.armed = false
	g.mu.Unlock()
	if hold {
		close(g.held)
		<-g.release
	}
}

// NewConnectedStackForTest builds the stack on the classic or containerd store.
func NewConnectedStackForTest(t *testing.T, store string) *ConnectedStack {
	t.Helper()
	f := newLifecycleFixture(t)
	f.containerd = store == "containerd"
	gate := &manifestGate{}
	registryHandler := registryServer.New()
	// Candidate lookups reach the registry directly or through the daemon; both hold.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/manifests/1.0.0") {
			gate.hold()
		}
		registryHandler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	host := strings.TrimPrefix(server.URL, "http://")
	c := &ConnectedStack{f: f, Reference: host + "/app:1.0.0", gate: gate}
	ref, err := name.NewTag(c.Reference, name.Insecure)
	require.NoError(t, err)
	image := func(marker string) v1.Image {
		img, e := mutate.ConfigFile(empty.Image, &v1.ConfigFile{OS: "linux", Architecture: "amd64", Config: v1.Config{Labels: map[string]string{"example.marker": marker}}})
		require.NoError(t, e)
		require.NoError(t, remote.Write(ref, img, remote.WithContext(t.Context())))
		return img
	}
	old, next := image("old"), image("next")
	oldID, err := old.ConfigName()
	require.NoError(t, err)
	newID, err := next.ConfigName()
	require.NoError(t, err)
	newDigest, err := next.Digest()
	require.NoError(t, err)
	oldDigest, err := old.Digest()
	require.NoError(t, err)
	c.OldID, c.NewID, c.NewDigest = oldID.String(), newID.String(), newDigest.String()
	repository := strings.TrimSuffix(c.Reference, ":1.0.0")
	f.repoDigests = map[string][]string{c.OldID: {repository + "@" + oldDigest.String()}, c.NewID: {repository + "@" + c.NewDigest}}
	if f.containerd {
		// A single-platform image's containerd ID is its manifest digest; the
		// config digest differs.
		c.OldID, c.NewID = oldDigest.String(), newDigest.String()
		f.repoDigests = map[string][]string{c.OldID: {repository + "@" + c.OldID}, c.NewID: {repository + "@" + c.NewID}}
	}
	require.NoError(t, f.db.Create(&registryService.ContainerRegistry{URL: server.URL, Enabled: true, Insecure: true, RegistryType: "generic"}).Error)
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte("services:\n  app:\n    image: "+c.Reference+"\n"), 0600))
	f.mu.Lock()
	f.tags = map[string]string{c.Reference: c.OldID, c.OldID: c.OldID, c.NewID: c.NewID}
	app := f.workloads["app"]
	app.Reference, app.ImageID = c.Reference, c.OldID
	f.workloads["app"] = app
	f.onPull = func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		// The fixture records every pulled reference as its synthetic new image.
		for pulled, id := range f.tags {
			if id == lifecycleNewID || id == lifecycleDigest {
				f.tags[pulled] = c.NewID
			}
		}
		f.tags[c.Reference] = c.NewID
	}
	// The daemon resolves the tag's registry digest live, as Docker does.
	f.distribution = func(lookup string) (string, bool) {
		if lookup != c.Reference {
			return "", false
		}
		gate.hold()
		desc, e := remote.Head(ref, remote.WithContext(t.Context()))
		if e != nil {
			return "", false
		}
		return desc.Digest.String(), true
	}
	f.mu.Unlock()
	f.establishBaseline()
	return c
}

func (c *ConnectedStack) ProjectID() string                        { return c.f.project.ID }
func (c *ConnectedStack) DB() *database.DB                         { return c.f.db }
func (c *ConnectedStack) Projects() *ProjectService                { return c.f.service }
func (c *ConnectedStack) Updates() *imageupdate.ImageUpdateService { return c.f.updates }
func (c *ConnectedStack) Settings() *settings.SettingsService      { return c.f.settings }
func (c *ConnectedStack) Docker() *docker.DockerClientService      { return c.f.daemon }
func (c *ConnectedStack) Events() *event.EventService              { return c.f.events }
func (c *ConnectedStack) Images() *image.ImageService              { return c.f.images }
func (c *ConnectedStack) Activity() *activity.ActivityService      { return c.f.activity }
func (c *ConnectedStack) Registries() *registryService.ContainerRegistryService {
	return c.f.registries
}

// HoldNextManifest arms the gate: the next registry digest lookup of the tag blocks
// after held closes until release is called.
func (c *ConnectedStack) HoldNextManifest() (held <-chan struct{}, release func()) {
	c.gate.mu.Lock()
	defer c.gate.mu.Unlock()
	c.gate.armed, c.gate.held, c.gate.release = true, make(chan struct{}), make(chan struct{})
	return c.gate.held, sync.OnceFunc(func() { close(c.gate.release) })
}

// InstallCandidate prepares a stack update of app through the production entry
// (its preflight runs the wired update checker) and runs the returned intent
// through the real lifecycle: deploy, observation, install stamp and acknowledgement.
func (c *ConnectedStack) InstallCandidate() (activityDTO.RuntimeSnapshot, error) {
	ctx := c.f.t.Context()
	_, current, err := c.f.service.lifecycleCurrent(ctx, c.f.project.ID, c.f.registration)
	if err != nil {
		return activityDTO.RuntimeSnapshot{}, err
	}
	intent, err := c.f.service.PrepareImageLifecycle(ctx, c.f.project.ID, c.f.registration, dto.LifecycleRequest{ExpectedRevision: current.SavedRevision, Services: []string{"app"}})
	if err != nil {
		return activityDTO.RuntimeSnapshot{}, err
	}
	return c.f.wait(c.f.admit(intent)), nil
}

// Running is the image ID the app container runs.
func (c *ConnectedStack) Running() string {
	c.f.mu.Lock()
	defer c.f.mu.Unlock()
	return c.f.workloads["app"].ImageID
}
