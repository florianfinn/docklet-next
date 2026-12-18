// Source: docklet-next/issues/594
// Revision: 48d8f45d867a7a41e571b59382b291c350d3ce42
// Retrieved: 2026-11-24
// License: Apache-2.0
// Deviations: Original reason producers and read-only eligibility regression proofs. #745 review: bounded alias walk and services-level merges.

package project

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

func TestImageUpdateEligibilityReadOnlyReasons(t *testing.T) {
	for _, tc := range []struct{ name, source, reason, service, variable string }{
		{"literal", lifecycleOriginal, "", "", ""},
		{"variable", strings.Replace(lifecycleOriginal, "registry.example.com/app:1.0.0", "${SERVICE_IMAGE:-registry.example.com/app:1.0.0}", 1), "variable-reference", "app", "SERVICE_IMAGE"},
		{"digest", strings.Replace(lifecycleOriginal, "registry.example.com/app:1.0.0", "registry.example.com/app@sha256:"+strings.Repeat("a", 64), 1), "digest-pinned", "app", ""},
		{"build", strings.Replace(lifecycleOriginal, "    image:", "    build: .\n    image:", 1), "build-service", "app", ""},
		{"include", "include: [included.yaml]\n" + lifecycleOriginal, "include-extends", "", ""},
		{"extends", strings.Replace(lifecycleOriginal, "    image:", "    extends: {file: included.yaml, service: app}\n    image:", 1), "include-extends", "", ""},
		// An alias key resolves to the anchored scalar, as the Compose loader reads it (S4-R1).
		{"aliased-extends", "x-k: &e extends\n" + lifecycleOriginal + "  worker:\n    *e : {service: app}\n", "include-extends", "", ""},
		{"unparsable", "services: [", "unparsable", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLifecycleFixture(t)
			path := filepath.Join(f.project.Path, "compose.yaml")
			require.NoError(t, os.WriteFile(path, []byte(tc.source), 0600))
			before, err := os.ReadFile(path)
			require.NoError(t, err)
			result, err := f.service.ImageUpdateEligibility(t.Context(), f.project.ID)
			require.NoError(t, err)
			var binding *imageDTO.Binding
			if result.Project != nil {
				binding = result.Project
			} else {
				for _, entry := range result.Services {
					if entry.Service == "app" {
						require.Equal(t, tc.reason == "", entry.Eligible)
						binding = entry.Binding
					}
				}
			}
			if tc.reason == "" {
				require.Nil(t, binding)
			} else {
				require.NotNil(t, binding)
				require.Equal(t, tc.reason, binding.Reason)
				require.Equal(t, tc.service, binding.Service)
				require.Equal(t, tc.variable, binding.Variable)
				require.Equal(t, map[bool]string{true: "service", false: "project"}[tc.service != ""], binding.Scope)
			}
			after, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, before, after)
			require.Zero(t, f.pulls)
			require.Zero(t, f.deploys)
			require.Zero(t, f.tagWrites)
			for _, table := range []string{"image_lifecycle_runs", "restore_points", "deployment_baselines"} {
				require.True(t, f.db.Migrator().HasTable(table))
				var n int64
				require.NoError(t, f.db.Table(table).Count(&n).Error)
				require.Zero(t, n)
			}
		})
	}
}

func TestBindingInputAndWriterReasons(t *testing.T) {
	t.Run("unwritable-file", func(t *testing.T) {
		f := newLifecycleFixture(t)
		path := filepath.Join(f.project.Path, "compose.yaml")
		require.NoError(t, os.Chmod(path, 0400))
		result, err := f.service.ImageUpdateEligibility(t.Context(), f.project.ID)
		require.NoError(t, err)
		require.NotNil(t, result.Project)
		require.Equal(t, "unwritable-file", result.Project.Reason)
	})
	for _, tc := range []struct {
		reason string
		change func(*life.Snapshot)
	}{
		{"file-missing", func(s *life.Snapshot) { s.Files = nil }},
		{"shared-image-anchor", func(s *life.Snapshot) {
			for i := range s.Files {
				if s.Files[i].Path != "compose.yaml" {
					continue
				}
				s.Files[i].Content = []byte("services:\n  app:\n    image: &shared registry.example.com/app:1.0.0\n  peer:\n    image: *shared\n")
			}
		}},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			f := newLifecycleFixture(t)
			snap, err := f.service.lifecycleInputs(context.Background(), f.project)
			require.NoError(t, err)
			tc.change(snap)
			_, err = lifecycleVersionFiles(snap, []dto.ImageSelection{{Service: "app", SourceReference: "registry.example.com/app:1.0.0", Reference: "registry.example.com/app:2.0.0", Kind: "version"}})
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.NotNil(t, problem.Problem.Binding)
			require.Equal(t, tc.reason, problem.Problem.Binding.Reason)
		})
	}
}

// The refusal code appears only at reviewed sites: the constructor that
// attaches a binding, the relay of an older agent's layout refusal, the relay and sender comparisons, and the AUTO-8 deploy
// point codes. Every bindingFailure call passes a declared literal reason.
func TestBindingRefusalConstructionGuard(t *testing.T) {
	const code = "update.image-binding-unsupported"
	allowed := map[string]int{
		"project/lifecycle_binding.go:bindingFailure":               1,
		"project/lifecycle_deploy.go:PrepareDeployPointWithOptions": 3,
		"updater/check_relay.go:relayedCheckRefusal":                1,
		"activity/runtime_layout_refusal.go:const":                  2,
		"activity/runtime_layout_refusal.go:runtimeTargetFailure":   1,
		"activity/runtime_sender.go:metadata":                       1,
	}
	field, ok := reflect.TypeFor[imageDTO.Binding]().FieldByName("Reason")
	require.True(t, ok)
	reasons := strings.Split(field.Tag.Get("enum"), ",")
	found := map[string]int{}
	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(strings.TrimPrefix(path, ".."+string(filepath.Separator)))
		for _, decl := range file.Decls {
			site := rel + ":const"
			if fn, ok := decl.(*ast.FuncDecl); ok {
				site = rel + ":" + fn.Name.Name
			}
			ast.Inspect(decl, func(node ast.Node) bool {
				switch n := node.(type) {
				case *ast.BasicLit:
					if value, _ := strconv.Unquote(n.Value); n.Kind == token.STRING && value == code {
						found[site]++
					}
				case *ast.Ident:
					// Counted by name: a use from another file of the package has no resolved Obj.
					if n.Name == "runtimeLayoutUnsupported" {
						found[site]++
					}
				case *ast.CallExpr:
					if name, ok := n.Fun.(*ast.Ident); ok && name.Name == "bindingFailure" && strings.HasPrefix(rel, "project/") {
						require.Len(t, n.Args, 2, site)
						lit, ok := n.Args[1].(*ast.BasicLit)
						require.True(t, ok, site)
						value, _ := strconv.Unquote(lit.Value)
						require.Contains(t, reasons, value, site)
					}
				}
				return true
			})
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, allowed, found)
}

func TestBindingCaptureMultipleAndOutsideFiles(t *testing.T) {
	for _, reason := range []string{"multiple-compose-files", "outside-project"} {
		t.Run(reason, func(t *testing.T) {
			f := newLifecycleFixture(t)
			if reason == "multiple-compose-files" {
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "extra.yaml"), []byte("services:\n  app:\n    environment:\n      EXTRA: example\n"), 0600))
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte("COMPOSE_FILE=compose.yaml:extra.yaml\n"), 0600))
			} else {
				require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(f.root), "shared.env"), []byte("EXAMPLE=public\n"), 0600))
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(strings.Replace(lifecycleOriginal, "    image:", "    env_file: ../../shared.env\n    image:", 1)), 0600))
			}
			_, err := f.service.lifecycleInputs(t.Context(), f.project)
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.NotNil(t, problem.Problem.Binding)
			require.Equal(t, reason, problem.Problem.Binding.Reason)
		})
	}
}

// A per-service version reference refusal keeps its service (AUTO-2), so the
// refusal text can name it.
func TestVersionReferenceRefusalNamesService(t *testing.T) {
	for source, want := range map[string]imageDTO.Binding{
		"registry.example.com/app:1.0.0@sha256:" + strings.Repeat("a", 64): {Scope: "service", Service: "app", Reason: "digest-pinned"},
		"registry.example.com/app:${APP_TAG}":                              {Scope: "service", Service: "app", Reason: "variable-reference", Variable: "APP_TAG", Shape: "tag"},
	} {
		_, err := lifecycleVersionReference("app", source, "2.0.0")
		var problem *imageDTO.OperationError
		require.ErrorAs(t, err, &problem)
		require.Equal(t, want, *problem.Problem.Binding)
	}
}

// withServiceKey adds one key to the fixture's app service.
func withServiceKey(line string) string {
	return strings.Replace(lifecycleOriginal, "    env_file: service.env\n", "    env_file: service.env\n    "+line+"\n", 1)
}

// #735: every outside-project producer names the input it refused.
func TestOutsideProjectRefusalNamesInput(t *testing.T) {
	for name, tc := range map[string]struct{ compose, want string }{
		"env_file": {compose: strings.Replace(lifecycleOriginal, "env_file: service.env", "env_file: ../../shared.env", 1), want: "../../shared.env"},
		"configs":  {compose: withServiceKey("configs: [app_config]") + "configs:\n  app_config:\n    file: ../../shared.conf\n", want: "../../shared.conf"},
		"secrets":  {compose: withServiceKey("secrets: [app_secret]") + "secrets:\n  app_secret:\n    file: ../../shared.secret\n", want: "../../shared.secret"},
		// Resolved inputs may carry interpolated values or host paths, so they stay unnamed.
		"resolved": {compose: strings.Replace(lifecycleOriginal, "    env_file:", "    label_file: ../../shared.env\n    env_file:", 1)},
		"too long": {compose: strings.Replace(lifecycleOriginal, "env_file: service.env", "env_file: ../../"+strings.Repeat("a", 507), 1)},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLifecycleFixture(t)
			for _, file := range []string{"shared.env", "shared.conf", "shared.secret"} {
				require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(f.root), file), []byte("EXAMPLE=public\n"), 0600))
			}
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(tc.compose), 0600))
			_, err := f.service.lifecycleInputs(t.Context(), f.project)
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.Equal(t, imageDTO.Binding{Scope: "project", Reason: "outside-project", Path: tc.want}, *problem.Problem.Binding)
		})
	}
}

// #745: only env_file entries Compose applies to a service count as inputs;
// anchors and merge keys that a service uses still count.
func TestOutsideProjectEnvFileOnlyWhereComposeApplies(t *testing.T) {
	for name, tc := range map[string]struct {
		compose string
		want    string
	}{
		"unused extension": {compose: "x-defaults:\n  env_file: ../../shared.env\n" + lifecycleOriginal},
		"unused anchor":    {compose: "x-defaults: &defaults\n  env_file:\n    - path: ../../shared.env\n" + lifecycleOriginal},
		"service level":    {compose: strings.Replace(lifecycleOriginal, "env_file: service.env", "env_file: ../../shared.env", 1), want: "../../shared.env"},
		"merged anchor":    {compose: "x-defaults: &defaults\n  env_file: ../../shared.env\n" + strings.Replace(lifecycleOriginal, "    env_file: service.env\n", "    <<: *defaults\n", 1), want: "../../shared.env"},
		"aliased value":    {compose: "x-files: &files\n  - path: ../../shared.env\n" + strings.Replace(lifecycleOriginal, "env_file: service.env", "env_file: *files", 1), want: "../../shared.env"},
		// A service merged in at the services level is a service Compose loads.
		// The YAML decoder merges any key tagged !!merge, not only a plain "<<".
		"tagged merge":   {compose: "x-services: &more\n  extra:\n    image: registry.example.com/extra:1.0.0\n    env_file: ../../shared.env\n" + strings.Replace(lifecycleOriginal, "services:\n", "services:\n  !!merge more: *more\n", 1), want: "../../shared.env"},
		"merged service": {compose: "x-services: &more\n  extra:\n    image: registry.example.com/extra:1.0.0\n    env_file: ../../shared.env\n" + strings.Replace(lifecycleOriginal, "services:\n", "services:\n  <<: *more\n", 1), want: "../../shared.env"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLifecycleFixture(t)
			require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(f.root), "shared.env"), []byte("EXAMPLE=public\n"), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(tc.compose), 0600))
			_, err := f.service.lifecycleInputs(t.Context(), f.project)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.Equal(t, imageDTO.Binding{Scope: "project", Reason: "outside-project", Path: tc.want}, *problem.Problem.Binding)
		})
	}
}

// #751: the pre-scan selects services as the loader does with the project's
// COMPOSE_PROFILES. A service of an inactive profile is never loaded, so its
// env_file is no input; an active one still refuses and names the path. A
// profiles value the scan cannot read literally, an override file and a
// COMPOSE_FILE selection keep every service in the scan.
func TestOutsideProjectEnvFileFollowsProfiles(t *testing.T) {
	debug := func(profiles string) string {
		return lifecycleOriginal + "  debug:\n    image: registry.example.com/debug:1.0.0\n    profiles: " + profiles + "\n    env_file: ../../shared.env\n"
	}
	for name, tc := range map[string]struct {
		compose, env, override, want string
	}{
		"inactive profile":        {compose: debug("[debug]")},
		"other profile active":    {compose: debug("[debug]"), env: "COMPOSE_PROFILES=tools\n"},
		"merged inactive profile": {compose: "x-debug: &debug\n  profiles: [debug]\n" + lifecycleOriginal + "  debug:\n    <<: *debug\n    image: registry.example.com/debug:1.0.0\n    env_file: ../../shared.env\n"},
		"active profile":          {compose: debug("[debug]"), env: "COMPOSE_PROFILES=tools,debug\n", want: "../../shared.env"},
		"all profiles":            {compose: debug("[debug]"), env: "COMPOSE_PROFILES=*\n", want: "../../shared.env"},
		"empty profiles":          {compose: debug("[]"), want: "../../shared.env"},
		"interpolated profile":    {compose: debug("[\"${DEBUG_PROFILE:-debug}\"]"), want: "../../shared.env"},
		// Compose removes a !reset value before selecting profiles: the service is active.
		"reset profile":    {compose: debug("!reset [debug]"), want: "../../shared.env"},
		"non-string entry": {compose: debug("[1]"), env: "COMPOSE_PROFILES=tools\n", want: "../../shared.env"},
		"tagged service":   {compose: strings.Replace(debug("[debug]"), "  debug:\n", "  debug: !override\n", 1), want: "../../shared.env"},
		// An override file or a COMPOSE_FILE selection can add an active profile to the service.
		"override file":    {compose: debug("[debug]"), env: "COMPOSE_PROFILES=tools\n", override: "services:\n  debug:\n    profiles: [tools]\n", want: "../../shared.env"},
		"COMPOSE_FILE set": {compose: debug("[debug]"), env: "COMPOSE_FILE=compose.yaml\n", want: "../../shared.env"},
		// A later YAML document can add an active profile to the service.
		"second document": {compose: debug("[debug]") + "---\nservices:\n  debug:\n    profiles: [tools]\n", env: "COMPOSE_PROFILES=tools\n", want: "../../shared.env"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLifecycleFixture(t)
			require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(f.root), "shared.env"), []byte("EXAMPLE=public\n"), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(tc.compose), 0600))
			if tc.env != "" {
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte(tc.env), 0600))
			}
			if tc.override != "" {
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.override.yaml"), []byte(tc.override), 0600))
			}
			_, err := f.service.lifecycleInputs(t.Context(), f.project)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.NotNil(t, problem.Problem.Binding, "refusal %s", problem.Problem.Code)
			require.Equal(t, imageDTO.Binding{Scope: "project", Reason: "outside-project", Path: tc.want}, *problem.Problem.Binding)
		})
	}
}

// #757: Compose keeps only the configs and secrets that loaded services
// reference (service configs and secrets, build secrets), so an outside file
// of an unused definition is no input. A definition an active service uses
// still refuses and names the path. References the scan cannot read
// literally, an override file and a COMPOSE_FILE selection count every
// definition.
func TestOutsideProjectConfigsAndSecretsFollowReferences(t *testing.T) {
	const definitions = "configs:\n  app_config:\n    file: ../../shared.conf\nsecrets:\n  app_secret:\n    file: ../../shared.secret\n"
	debug := func(key string) string {
		return lifecycleOriginal + "  debug:\n    image: registry.example.com/debug:1.0.0\n    profiles: [debug]\n    " + key + "\n" + definitions
	}
	for name, tc := range map[string]struct {
		compose, env, override, want string
	}{
		"unused definitions":      {compose: lifecycleOriginal + definitions},
		"used config":             {compose: withServiceKey("configs: [app_config]") + definitions, want: "../../shared.conf"},
		"used secret long syntax": {compose: withServiceKey("secrets:\n      - source: app_secret\n        target: token") + definitions, want: "../../shared.secret"},
		"build secret":            {compose: withServiceKey("build:\n      context: .\n      secrets: [app_secret]") + definitions, want: "../../shared.secret"},
		"other definition used":   {compose: withServiceKey("configs: [local_config]") + strings.Replace(definitions, "configs:\n", "configs:\n  local_config:\n    file: ./local.conf\n", 1)},
		"inactive profile user":   {compose: debug("secrets: [app_secret]")},
		"active profile user":     {compose: debug("secrets: [app_secret]"), env: "COMPOSE_PROFILES=debug\n", want: "../../shared.secret"},
		"merged definition used":  {compose: "x-configs: &more\n  app_config:\n    file: ../../shared.conf\n" + withServiceKey("configs: [app_config]") + "configs:\n  <<: *more\n", want: "../../shared.conf"},
		"aliased file used":       {compose: "x-path: &path ../../shared.conf\n" + withServiceKey("configs: [app_config]") + "configs:\n  app_config:\n    file: *path\n", want: "../../shared.conf"},
		"interpolated reference":  {compose: withServiceKey("configs: [\"${APP_CONFIG:-local_config}\"]") + definitions, want: "../../shared.conf"},
		"tagged reference list":   {compose: withServiceKey("configs: !override [local_config]") + definitions, want: "../../shared.conf"},
		"override file":           {compose: lifecycleOriginal + definitions, override: "services:\n  app:\n    configs: [app_config]\n", want: "../../shared.conf"},
		"COMPOSE_FILE set":        {compose: lifecycleOriginal + definitions, env: "COMPOSE_FILE=compose.yaml\n", want: "../../shared.conf"},
		// Review R1-01..R1-03: what the raw scan cannot read as the loader does keeps every definition.
		"second document reference": {compose: lifecycleOriginal + definitions + "---\nservices:\n  app:\n    configs: [app_config]\n", want: "../../shared.conf"},
		"aliased definition key":    {compose: "x-key: &config_key app_config\n" + withServiceKey("configs: [app_config]") + "configs:\n  *config_key :\n    file: ../../shared.conf\n", want: "../../shared.conf"},
		// An alias key named like a direct key still decodes to its own definition.
		"alias key collides with direct key": {compose: "x-key: &app_config extra_config\nx-more: &more\n  *app_config :\n    file: ../../shared.conf\n" + withServiceKey("configs: [extra_config]") + "configs:\n  <<: *more\n  app_config:\n    file: ./local.conf\n", want: "../../shared.conf"},
		// Repeated keys in one mapping: the decoder assigns them in order, so the later one is used.
		"later repeated definition key": {compose: "x-key: &k app_config\n" + withServiceKey("configs: [app_config]") + "configs:\n  app_config:\n    file: ./local.conf\n  *k :\n    file: ../../shared.conf\n", want: "../../shared.conf"},
		"later repeated file key":       {compose: "x-file: &f file\n" + withServiceKey("configs: [app_config]") + "configs:\n  app_config:\n    file: ./local.conf\n    *f : ../../shared.conf\n", want: "../../shared.conf"},
		"reset merge source":            {compose: withServiceKey("<<: [!reset {configs: [local_config]}, {configs: [app_config]}]") + strings.Replace(definitions, "configs:\n", "configs:\n  local_config:\n    file: ./local.conf\n", 1), want: "../../shared.conf"},
		// Review R1-04: service mounts are unique by target and the last entry wins.
		"later local mount same target":   {compose: withServiceKey("configs:\n      - source: app_config\n        target: /etc/app.conf\n      - source: local_config\n        target: /etc/app.conf") + strings.Replace(definitions, "configs:\n", "configs:\n  local_config:\n    file: ./local.conf\n", 1)},
		"short and long same target":      {compose: withServiceKey("configs:\n      - app_config\n      - source: local_config\n        target: /app_config") + strings.Replace(definitions, "configs:\n", "configs:\n  local_config:\n    file: ./local.conf\n", 1)},
		"later outside mount same target": {compose: withServiceKey("configs:\n      - source: local_config\n        target: /etc/app.conf\n      - source: app_config\n        target: /etc/app.conf") + strings.Replace(definitions, "configs:\n", "configs:\n  local_config:\n    file: ./local.conf\n", 1), want: "../../shared.conf"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLifecycleFixture(t)
			for _, file := range []string{"shared.conf", "shared.secret"} {
				require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(f.root), file), []byte("EXAMPLE=public\n"), 0600))
			}
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "local.conf"), []byte("EXAMPLE=public\n"), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.yaml"), []byte(tc.compose), 0600))
			if tc.env != "" {
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, ".env"), []byte(tc.env), 0600))
			}
			if tc.override != "" {
				require.NoError(t, os.WriteFile(filepath.Join(f.project.Path, "compose.override.yaml"), []byte(tc.override), 0600))
			}
			_, err := f.service.lifecycleInputs(t.Context(), f.project)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.NotNil(t, problem.Problem.Binding, "refusal %s", problem.Problem.Code)
			require.Equal(t, imageDTO.Binding{Scope: "project", Reason: "outside-project", Path: tc.want}, *problem.Problem.Binding)
		})
	}
}

// Review V3-01: one walk per service serves the profile, env_file and
// reference checks, so a valid generated project with many services and
// fields stays within the scan budget.
func TestOutsideProjectScanBudgetFitsGeneratedProject(t *testing.T) {
	var compose strings.Builder
	compose.WriteString("services:\n")
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&compose, "  s%d:\n    profiles: [p]\n    env_file: ./service.env\n    configs: []\n    secrets: []\n    build: .\n    image: registry.example.com/app:1.0.0\n", i)
		for j := 0; j < 18; j++ {
			fmt.Fprintf(&compose, "    x-%d: v\n", j)
		}
	}
	var document yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(compose.String()), &document))
	path, outside, err := outsideBindingInput(&document, []string{"/srv/projects"}, "/srv/projects/app", "/srv/projects/app", []string{"p"}, true)
	require.NoError(t, err)
	require.False(t, outside)
	require.Empty(t, path)
}

// #745 review R-4: the raw-node walk runs before Compose validates aliases, so
// cyclic, exponentially expanding or repeatedly scanned wide aliases end the
// walk as unparsable.
func TestOutsideProjectScanBoundsAliases(t *testing.T) {
	bomb := "x-0: &a0 [./service.env]\n"
	for i := 1; i <= 20; i++ {
		bomb += fmt.Sprintf("x-%d: &a%d [*a%d, *a%d]\n", i, i, i-1, i-1)
	}
	var wide strings.Builder
	wide.WriteString("x-wide: &wide\n")
	for i := 0; i < 60000; i++ {
		fmt.Fprintf(&wide, "  k%d: v\n", i)
	}
	for name, compose := range map[string]string{
		// Every inspected key counts: two services merging one wide source exceed the budget.
		"wide merge":  wide.String() + "services:\n  app:\n    <<: *wide\n    image: registry.example.com/app:1.0.0\n  web:\n    <<: *wide\n    image: registry.example.com/web:1.0.0\n",
		"cyclic":      "services:\n  app:\n    image: registry.example.com/app:1.0.0\n    env_file: &loop [*loop]\n",
		"exponential": bomb + "services:\n  app:\n    image: registry.example.com/app:1.0.0\n    env_file: *a20\n",
		// Review V3-02: a lookup that exhausts the walk before its first value still refuses.
		"exhausted before services": wide.String() + "<<: [*wide, *wide, {services: {app: {image: registry.example.com/app:1.0.0, env_file: ../shared.env}}}]\n",
	} {
		t.Run(name, func(t *testing.T) {
			var document yaml.Node
			require.NoError(t, yaml.Unmarshal([]byte(compose), &document))
			path, outside, err := outsideBindingInput(&document, []string{"/srv/projects"}, "/srv/projects/app", "/srv/projects/app", nil, true)
			var problem *imageDTO.OperationError
			require.ErrorAs(t, err, &problem)
			require.Equal(t, "unparsable", problem.Problem.Binding.Reason)
			require.False(t, outside)
			require.Empty(t, path)
		})
	}
}
