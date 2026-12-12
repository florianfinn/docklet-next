// Source: docklet-next/issues/844
// Revision: 4085e2fc9bea02a0bf98188b63b37a79547579d1
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original env rewrite byte, differential, sharing and safety proofs.

package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
)

func TestEnvAssignmentBytes(t *testing.T) {
	for _, tc := range []struct{ before, after string }{
		{"# comment\nTAG=old\nOTHER=keep\n", "# comment\nTAG=new\nOTHER=keep\n"},
		{"export TAG='old' # keep\r\n", "export TAG='new' # keep\r\n"},
		{"TAG=\"old\"\n", "TAG=\"new\"\n"},
		{"TAG=first\nTAG=old", "TAG=first\nTAG=new"},
		{"TAG=\n", "TAG=new\n"},
		{"TAG= # keep\n", "TAG=new # keep\n"},
		{"export\tTAG=old\n", "export\tTAG=new\n"},
		{"OTHER=keep\r\n", "OTHER=keep\r\nTAG=new\r\n"},
		{"OTHER=keep", "OTHER=keep\nTAG=new\n"},
		{"TAG='old\\ntext'\n", "TAG='new'\n"},
	} {
		actual, err := rewriteEnvAssignment([]byte(tc.before), "TAG", "new")
		require.NoError(t, err)
		require.Equal(t, tc.after, string(actual))
	}
	_, err := rewriteEnvAssignment([]byte("TAG='multi\nline'\n"), "TAG", "new")
	require.Error(t, err)
}

func envSnapshot(t *testing.T, extra, env, image, opt string) (*lifecycleFixture, *life.Snapshot) {
	t.Helper()
	f := newLifecycleFixture(t)
	source := "services:\n  app:\n    image: " + image + "\n    labels:\n      docklet.update.env-write: \"" + opt + "\"\n" + extra
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(source), 0600))
	if env == "" {
		require.NoError(t, os.Remove(filepath.Join(f.project.Path, ".env")))
	}
	if env != "" {
		require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte(env), 0600))
	}
	snap, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	return f, snap
}
func envSelection() dto.ImageSelection {
	return dto.ImageSelection{Service: "app", SourceReference: "registry.example.com/app:1.0.0", Reference: "registry.example.com/app:1.1.0", Kind: "version"}
}
func TestEnvVersionProofAndCachedSnapshot(t *testing.T) {
	f, snapshot := envSnapshot(t, "", "# keep\nTAG='1.0.0'\n", "registry.example.com/app:${TAG}", "true")
	before := mustLifecycleJSON(snapshot)
	desired, err := lifecycleVersionFiles(snapshot, []dto.ImageSelection{envSelection()})
	require.NoError(t, err)
	require.Equal(t, before, mustLifecycleJSON(snapshot))
	require.Equal(t, "registry.example.com/app:1.1.0", desired.Model.Services["app"].Image)
	for _, file := range desired.Files {
		if file.Path == ".env" {
			require.Equal(t, "# keep\nTAG='1.1.0'\n", string(file.Content))
		}
	}
	content, err := os.ReadFile(filepath.Join(f.project.Path, ".env"))
	require.NoError(t, err)
	require.Equal(t, "# keep\nTAG='1.0.0'\n", string(content))
}
func TestEnvNonImageConsumersRefused(t *testing.T) {
	for _, extra := range []string{
		"      example.version: '${TAG}'\n",
		"    environment: {VERSION: '${TAG}'}\n",
		"    volumes: ['./${TAG}:/data']\n",
		"    env_file: .env\n",
		"  sleeping:\n    profiles: [sleep]\n    image: busybox:1\n    environment: {VERSION: '${TAG}'}\n",
	} {
		t.Run(strings.ReplaceAll(extra, "/", "_"), func(t *testing.T) {
			_, snapshot := envSnapshot(t, extra, "TAG=1.0.0\n", "registry.example.com/app:${TAG}", "true")
			_, err := lifecycleVersionFiles(snapshot, []dto.ImageSelection{envSelection()})
			requireEnvRefusal(t, err, "variable-shared")
			want := "app"
			if strings.Contains(extra, "sleeping:") {
				want = "sleeping"
			}
			require.Equal(t, want, err.(*imageDTO.OperationError).Problem.Binding.Service)
		})
	}
	_, snapshot := envSnapshot(t, "", "TAG=1.0.0\n", "registry.example.com/app:${TAG}", "true")
	_, err := lifecycleVersionFiles(snapshot, []dto.ImageSelection{envSelection()}, true)
	requireEnvRefusal(t, err, "variable-shared")
}
func TestEnvOptInAndSharedSelection(t *testing.T) {
	for _, opt := range []string{"", "yes", "false"} {
		t.Run("opt-in/"+opt, func(t *testing.T) {
			_, snapshot := envSnapshot(t, "", "TAG=1.0.0\n", "registry.example.com/app:${TAG}", opt)
			_, err := lifecycleVersionFiles(snapshot, []dto.ImageSelection{envSelection()})
			requireEnvRefusal(t, err, "variable-reference")
		})
	}
	for _, mode := range []string{"not-selected", "peer-not-opted", "together", "differing-value", "outside-root"} {
		t.Run(mode, func(t *testing.T) {
			extra := "  peer:\n    image: registry.example.com/app:${TAG}\n    labels: {docklet.update.env-write: 'true'}\n"
			_, snapshot := envSnapshot(t, extra, "TAG=1.0.0\n", "registry.example.com/app:${TAG}", "true")
			peer := envSelection()
			peer.Service = "peer"
			selections := []dto.ImageSelection{envSelection(), peer}
			switch mode {
			case "not-selected":
				selections = selections[:1]
			case "peer-not-opted":
				svc := snapshot.Model.Services["peer"]
				svc.Labels[envWriteLabel] = "false"
				snapshot.Model.Services["peer"] = svc
			case "differing-value":
				selections[1].Reference = "registry.example.com/app:1.2.0"
			case "outside-root":
				snapshot.Outside = []life.ExternalInput{{Path: "external.env"}}
			}
			_, err := lifecycleVersionFiles(snapshot, selections)
			if mode == "together" {
				require.NoError(t, err)
			} else if mode == "outside-root" {
				requireEnvRefusal(t, err, "variable-external")
			} else {
				requireEnvRefusal(t, err, "variable-shared")
			}
		})
	}
}
func TestEnvDefaultAppend(t *testing.T) {
	_, snapshot := envSnapshot(t, "", "", "registry.example.com/app:${TAG:-1.0.0}", "true")
	desired, err := lifecycleVersionFiles(snapshot, []dto.ImageSelection{envSelection()})
	require.NoError(t, err)
	for _, file := range desired.Files {
		if file.Path == ".env" {
			require.True(t, file.Present)
			require.Equal(t, "TAG=1.1.0\n", string(file.Content))
		}
	}
}
func TestEnvPathLinksAndParentSwap(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "actual"), []byte("TAG=1\n"), 0600))
	require.NoError(t, os.Symlink("actual", filepath.Join(root, ".env")))
	requireEnvRefusal(t, checkEnvPath(root, false), "variable-external")
	require.NoError(t, os.Remove(filepath.Join(root, ".env")))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".env"), nil, 0600))
	guard, err := openEnvPath(root, false)
	require.NoError(t, err)
	defer guard.close()
	moved := root + "-moved"
	require.NoError(t, os.Rename(root, moved))
	defer os.RemoveAll(moved)
	require.NoError(t, os.Mkdir(root, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".env"), nil, 0600))
	requireEnvRefusal(t, guard.verify(), "variable-external")
	link := filepath.Join(t.TempDir(), "linked")
	require.NoError(t, os.Symlink(root, link))
	requireEnvRefusal(t, checkEnvPath(link, false), "variable-external")
}

func TestEnvExternalAndDigestRefused(t *testing.T) {
	for _, mode := range []string{"linked", "overlay", "recorded", "digest"} {
		t.Run(mode, func(t *testing.T) {
			f, snapshot := envSnapshot(t, "", "TAG=1.0.0\n", "registry.example.com/app:${TAG:-1.0.0}", "true")
			switch mode {
			case "linked":
				path := filepath.Join(f.project.Path, ".env")
				require.NoError(t, os.Rename(path, path+".actual"))
				require.NoError(t, os.Symlink(".env.actual", path))
			case "overlay":
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "overlay.env"), []byte("TAG=1.0.0\n"), 0600))
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte("COMPOSE_ENV_FILES=overlay.env\n"), 0600))
				var err error
				snapshot, err = f.service.lifecycleInputs(t.Context(), f.project)
				require.NoError(t, err)
			case "recorded":
				_, _, snapshot, _ = recordedLifecycle(t, f)
			case "digest":
				svc := snapshot.Model.Services["app"]
				svc.Image = "registry.example.com/app@sha256:" + strings.Repeat("a", 64)
				snapshot.Model.Services["app"] = svc
			}
			before := lifecycleFile(t, f, ".env")
			_, err := lifecycleVersionFiles(snapshot, []dto.ImageSelection{envSelection()})
			reason := "variable-external"
			if mode == "digest" {
				reason = "digest-pinned"
			}
			requireEnvRefusal(t, err, reason)
			require.Equal(t, before, lifecycleFile(t, f, ".env"))
			require.Zero(t, f.pulls)
			require.Zero(t, f.deploys)
		})
	}
}
func TestEnvNestedRootAndWholeImage(t *testing.T) {
	f, _ := envSnapshot(t, "", "IMAGE='registry.example.com/app:1.0.0'\n", "${IMAGE}", "true")
	require.NoError(t, os.Mkdir(filepath.Join(f.project.Path, "repo"), 0700))
	require.NoError(t, os.Rename(filepath.Join(f.project.Path, "compose.yaml"), filepath.Join(f.project.Path, "repo", "compose.yaml")))
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte("COMPOSE_FILE=repo/compose.yaml\nIMAGE='registry.example.com/app:1.0.0'\n"), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	desired, err := lifecycleVersionFiles(snapshot, []dto.ImageSelection{envSelection()})
	require.NoError(t, err)
	for _, file := range desired.Files {
		if file.Path == ".env" {
			require.Equal(t, "COMPOSE_FILE=repo/compose.yaml\nIMAGE='registry.example.com/app:1.1.0'\n", string(file.Content))
		}
	}
}

func TestEnvOptInEligibility(t *testing.T) {
	f, _ := envSnapshot(t, "", "TAG=1.0.0\n", "registry.example.com/app:${TAG}", "true")
	eligibility, err := f.service.ImageUpdateEligibility(t.Context(), f.project.ID)
	require.NoError(t, err)
	require.Nil(t, eligibility.Project)
	require.Len(t, eligibility.Services, 1)
	require.True(t, eligibility.Services[0].Eligible)
	require.Nil(t, eligibility.Services[0].Binding)
}

func TestEnvInactiveFileCaptured(t *testing.T) {
	f, _ := envSnapshot(t, "", "TAG=1.0.0\n", "registry.example.com/app:${TAG}", "true")
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "inactive.env"), []byte("OTHER=keep\n"), 0600))
	source := lifecycleFile(t, f, "compose.yaml") + "  sleeping:\n    profiles: [sleep]\n    image: busybox:1\n    env_file: inactive.env\n"
	require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(source), 0600))
	snapshot, err := f.service.lifecycleInputs(t.Context(), f.project)
	require.NoError(t, err)
	found := false
	for _, file := range snapshot.Files {
		if file.Path == "inactive.env" {
			found = true
		}
	}
	require.True(t, found)
	_, err = lifecycleVersionFiles(snapshot, []dto.ImageSelection{envSelection()})
	require.NoError(t, err)
}
