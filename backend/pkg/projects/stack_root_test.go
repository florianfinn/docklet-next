// Source: docklet-next/issues/833
// Revision: f295fb4032f8521466d00f59cd9523842fccc28b
// Retrieved: 2026-12-10
// License: Apache-2.0
// Deviations: Original tests for the stack root rule.

package projects

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/florianfinn/docklet-next/types/project"
)

// nestedStack builds <projects>/example with a root .env selecting repo/docker-compose.yml.
func nestedStack(t *testing.T, compose string) (projectsDir, root, file string) {
	t.Helper()
	projectsDir = t.TempDir()
	root = filepath.Join(projectsDir, "example")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "repo"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".env"), []byte("COMPOSE_FILE=repo/docker-compose.yml\nFOO=fromroot\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "repo", ".env"), []byte("FOO=fromrepo\n"), 0o600))
	file = filepath.Join(root, "repo", "docker-compose.yml")
	require.NoError(t, os.WriteFile(file, []byte(compose), 0o600))
	return projectsDir, root, file
}

const nestedCompose = "name: edge\nservices:\n  app:\n    image: registry.example.com/app:1.0.0\n    environment:\n      X: ${FOO}\n    volumes:\n      - ./data:/data\n"

func TestStackRootForComposeFile(t *testing.T) {
	projectsDir, root, file := nestedStack(t, nestedCompose)
	require.Equal(t, root, StackRootForComposeFile(t.Context(), projectsDir, file))
	require.Equal(t, filepath.Dir(file), StackRootForComposeFile(t.Context(), "", file), "no projects directory, no walk")

	// A grouping folder without COMPOSE_FILE is not a root for the stacks below it.
	group := filepath.Join(projectsDir, "group", "game")
	require.NoError(t, os.MkdirAll(group, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(projectsDir, "group", ".env"), []byte("TZ=UTC\n"), 0o600))
	flat := filepath.Join(group, "compose.yaml")
	require.NoError(t, os.WriteFile(flat, []byte(nestedCompose), 0o600))
	require.Equal(t, group, StackRootForComposeFile(t.Context(), projectsDir, flat))

	// An ancestor selecting another file is not this file's root.
	require.NoError(t, os.WriteFile(filepath.Join(projectsDir, "group", ".env"), []byte("COMPOSE_FILE=game/other.yaml\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(group, "other.yaml"), []byte(nestedCompose), 0o600))
	require.Equal(t, group, StackRootForComposeFile(t.Context(), projectsDir, flat))
}

// The root .env interpolates and a repo/.env is ignored; relative paths resolve
// from the base file's directory, as with `docker compose` run in the root.
func TestLoadComposeProjectNestedBaseUsesRootEnvironment(t *testing.T) {
	projectsDir, root, file := nestedStack(t, nestedCompose)
	model, err := LoadComposeProject(t.Context(), file, "example", projectsDir, false, nil, nil, nil, false, nil, nil, nil)
	require.NoError(t, err)
	require.Equal(t, "edge", model.Name)
	require.Equal(t, filepath.Join(root, "repo"), model.WorkingDir)
	require.Equal(t, root, ModelStackRoot(model))
	require.Equal(t, "fromroot", *model.Services["app"].Environment["X"])
	require.Equal(t, filepath.Join(root, "repo", "data"), model.Services["app"].Volumes[0].Source)
	require.Equal(t, []string{file}, model.ComposeFiles)

	_, _, err = LoadComposeProjectFromDir(t.Context(), root, "example", projectsDir, false, nil)
	require.NoError(t, err)
}

// A selection outside the root stays refused.
func TestNestedSelectionOutsideRootRefused(t *testing.T) {
	projectsDir, root, _ := nestedStack(t, nestedCompose)
	require.NoError(t, os.WriteFile(filepath.Join(projectsDir, "outside.yml"), []byte(nestedCompose), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".env"), []byte("COMPOSE_FILE=../outside.yml\n"), 0o600))
	_, err := DetectComposeFile(t.Context(), projectsDir, root)
	require.Error(t, err)
	require.Equal(t, "compose.selection-unsupported", ClassifyLoadError(err).Reason)
}

func TestNestedBaseMetadataReadsRootEnvironment(t *testing.T) {
	projectsDir, root, file := nestedStack(t, nestedCompose)
	meta, err := ParseArcaneComposeMetadata(t.Context(), file, projectsDir, false)
	require.NoError(t, err)
	require.Contains(t, meta.EnvFiles, filepath.Join(root, ".env"))
	require.NotContains(t, meta.EnvFiles, filepath.Join(root, "repo", ".env"))
}

// Validation resolves env_file from the base file's directory.
func TestValidateNestedBaseResolvesFromSubfolder(t *testing.T) {
	compose := "services:\n  app:\n    image: registry.example.com/app:1.0.0\n    env_file: ./app.env\n"
	projectsDir, root, _ := nestedStack(t, compose)
	require.NoError(t, os.WriteFile(filepath.Join(root, "repo", "app.env"), []byte("A=1\n"), 0o600))
	require.NoError(t, ValidateComposeContentForUpdate(t.Context(), projectsDir, root, "example", compose, nil, nil, "", false))
}

// The editor writes the selected base file, never a new file in the root.
func TestWriteComposeFileNestedBase(t *testing.T) {
	projectsDir, root, file := nestedStack(t, nestedCompose)
	require.NoError(t, WriteComposeFile(t.Context(), projectsDir, root, "services: {}\n"))
	got, err := os.ReadFile(file)
	require.NoError(t, err)
	require.Equal(t, "services: {}\n", string(got))
	for _, name := range ComposeFileCandidates() {
		require.NoFileExists(t, filepath.Join(root, name))
	}
}

// Containers created from the root record working_dir = root/repo; their
// recorded env file still attributes to the stack root.
func TestRecordedInputsNestedWorkingDirectory(t *testing.T) {
	projectsDir, root, file := nestedStack(t, nestedCompose)
	external := filepath.Join(projectsDir, "runtime.env")
	require.NoError(t, os.WriteFile(external, []byte("COMPOSE_FILE=repo/docker-compose.yml\nFOO=recorded\n"), 0o600))
	ctx := recordedContext(t, map[string]string{
		"com.docker.compose.project":              "edge",
		"com.docker.compose.project.working_dir":  filepath.Join(root, "repo"),
		"com.docker.compose.project.config_files": file,
		EnvironmentFileLabel:                      external,
	})
	input, err := ResolveComposeInputs(ctx, projectsDir, root, false)
	require.NoError(t, err)
	require.True(t, input.Recorded())
	model, err := LoadComposeProject(WithResolvedInputs(ctx, input), file, "example", projectsDir, false, nil, nil, nil, false, nil, nil, nil)
	require.NoError(t, err)
	require.Equal(t, "recorded", *model.Services["app"].Environment["X"])
}

// An independent child stack's labels never enter its parent's attribution.
func TestRecordedInputsIgnoreIndependentChildStack(t *testing.T) {
	projectsDir := t.TempDir()
	parent := filepath.Join(projectsDir, "parent")
	child := filepath.Join(parent, "child")
	require.NoError(t, os.MkdirAll(child, 0o750))
	parentFile := filepath.Join(parent, "compose.yaml")
	childFile := filepath.Join(child, "compose.yaml")
	require.NoError(t, os.WriteFile(parentFile, []byte(nestedCompose), 0o600))
	require.NoError(t, os.WriteFile(childFile, []byte(nestedCompose), 0o600))
	parentEnv := filepath.Join(projectsDir, "parent.env")
	childEnv := filepath.Join(projectsDir, "child.env")
	require.NoError(t, os.WriteFile(parentEnv, []byte("FOO=parent\n"), 0o600))
	require.NoError(t, os.WriteFile(childEnv, []byte("FOO=child\n"), 0o600))
	ctx := recordedContext(t,
		map[string]string{"com.docker.compose.project.working_dir": parent, "com.docker.compose.project.config_files": parentFile, EnvironmentFileLabel: parentEnv},
		map[string]string{"com.docker.compose.project.working_dir": child, "com.docker.compose.project.config_files": childFile, EnvironmentFileLabel: childEnv},
	)
	input, err := ResolveComposeInputs(ctx, projectsDir, parent, false)
	require.NoError(t, err)
	require.Equal(t, []string{parentEnv}, input.Paths)
}

// The value-free projection of a subfolder stack never carries recorded values.
func TestProjectionOfNestedRecordedStackHidesValues(t *testing.T) {
	projectsDir, root, file := nestedStack(t, nestedCompose)
	recorded := filepath.Join(root, "repo", ".env")
	require.NoError(t, os.WriteFile(recorded, []byte("FOO=private-sentinel\n"), 0o600))
	ctx := recordedContext(t, map[string]string{
		"com.docker.compose.project.working_dir":  filepath.Join(root, "repo"),
		"com.docker.compose.project.config_files": file,
		EnvironmentFileLabel:                      recorded,
	})
	input, err := ResolveComposeInputs(ctx, projectsDir, root, false)
	require.NoError(t, err)
	pinned := WithResolvedInputs(ctx, input)
	model, err := LoadComposeProject(pinned, file, "example", projectsDir, false, nil, nil, nil, false, nil, nil, nil)
	require.NoError(t, err)
	require.Equal(t, "private-sentinel", *model.Services["app"].Environment["X"])
	projection, err := ProjectServiceProjection(pinned, model, projectsDir, nil)
	require.NoError(t, err)
	body, err := json.Marshal(projection.Services)
	require.NoError(t, err)
	require.NotContains(t, string(body), "private-sentinel")
}

// Metadata of a recorded flat stack follows an include in a subfolder.
func TestRecordedMetadataFollowsSubfolderInclude(t *testing.T) {
	projectsDir := t.TempDir()
	dir := filepath.Join(projectsDir, "flat")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "sub"), 0o750))
	file := filepath.Join(dir, "compose.yaml")
	require.NoError(t, os.WriteFile(file, []byte("include: [sub/inc.yaml]\n"+nestedCompose[len("name: edge\n"):]), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sub", "inc.yaml"), []byte("services:\n  other:\n    image: registry.example.com/other:1.0.0\n"), 0o600))
	external := filepath.Join(projectsDir, "runtime.env")
	require.NoError(t, os.WriteFile(external, []byte("FOO=recorded\n"), 0o600))
	ctx := recordedContext(t, map[string]string{"com.docker.compose.project.working_dir": dir, "com.docker.compose.project.config_files": file, EnvironmentFileLabel: external})
	input, err := ResolveComposeInputs(ctx, projectsDir, dir, false)
	require.NoError(t, err)
	require.True(t, input.Recorded())
	meta, err := ParseArcaneComposeMetadata(WithResolvedInputs(ctx, input), file, projectsDir, false)
	require.NoError(t, err)
	require.Contains(t, meta.ComposeFiles, filepath.Join(dir, "sub", "inc.yaml"))
}

// Workspace operations never overwrite, rename, move or delete a subfolder
// Compose base, also not through its directory; other files there stay editable.
func TestWorkspaceProtectsSubfolderComposeBase(t *testing.T) {
	_, root, _ := nestedStack(t, nestedCompose)
	require.NoError(t, os.WriteFile(filepath.Join(root, "repo", "README.md"), []byte("x\n"), 0o600))
	opts := ProjectWorkspaceApplyOptions{ComposeFileName: "repo/docker-compose.yml"}
	for _, change := range []project.WorkspaceFileChange{
		{Operation: project.FileOpUpdateFile, RelativePath: "repo/docker-compose.yml", UploadIndex: new(0)},
		{Operation: project.FileOpRename, RelativePath: "repo/docker-compose.yml", NewName: "old.yml"},
		{Operation: project.FileOpRename, RelativePath: "repo", NewName: "checkout"},
		{Operation: project.FileOpMove, RelativePath: "repo", NewParentPath: "archive"},
		{Operation: project.FileOpDelete, RelativePath: "repo", Recursive: true},
	} {
		var uploads map[int][]byte
		if change.UploadIndex != nil {
			uploads = map[int][]byte{0: []byte("services: {}\n")}
		}
		err := ApplyProjectWorkspaceChanges(t.Context(), root, []project.WorkspaceFileChange{change}, uploads, opts)
		require.ErrorIs(t, err, ErrProjectWorkspaceProtectedPath, "%s %s", change.Operation, change.RelativePath)
	}
	require.FileExists(t, filepath.Join(root, "repo", "docker-compose.yml"))
	require.NoError(t, ApplyProjectWorkspaceChanges(t.Context(), root, []project.WorkspaceFileChange{{Operation: project.FileOpDelete, RelativePath: "repo/README.md"}}, nil, opts))
	require.NoError(t, os.WriteFile(filepath.Join(root, "notes.txt"), []byte("x\n"), 0o600))
	require.NoError(t, ApplyProjectWorkspaceChanges(t.Context(), root, []project.WorkspaceFileChange{{Operation: project.FileOpMove, RelativePath: "notes.txt", NewParentPath: "repo"}}, nil, opts), "ordinary files may move into the base's folder")
	require.FileExists(t, filepath.Join(root, "repo", "notes.txt"))
	require.NoError(t, os.WriteFile(filepath.Join(root, "docker-compose.yml.new"), []byte("x\n"), 0o600))
	err := ApplyProjectWorkspaceChanges(t.Context(), root, []project.WorkspaceFileChange{{Operation: project.FileOpRename, RelativePath: "docker-compose.yml.new", NewName: "docker-compose.yml"}}, nil, ProjectWorkspaceApplyOptions{ComposeFileName: "repo/docker-compose.yml"})
	require.ErrorIs(t, err, ErrProjectWorkspaceProtectedPath, "root compose names stay protected")
	entries, _, _, err := ReadProjectWorkspace(t.Context(), root, 5, "", opts.ComposeFileName, 0, 0)
	require.NoError(t, err)
	for _, entry := range entries {
		require.NotEqual(t, "repo/docker-compose.yml", entry.RelativePath, "protected config stays out of the workspace")
	}
}
