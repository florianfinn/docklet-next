// Source: docklet-next/issues/594
// Revision: 48d8f45d867a7a41e571b59382b291c350d3ce42
// Retrieved: 2026-11-24
// License: Apache-2.0
// Deviations: Original read-only image binding predicates and eligibility projection; #735 names the outside-project input; #745 counts only env_file inputs Compose applies to services; #751 only for services active under the loader's profiles; #757 configs and secrets only where an active service references them. Env files, not configs or secrets, may sit beside the stack inside the projects directory; the capture resolves them. #833: subfolder Compose base in lifecycle capture. M60 #841: stable version defaults, explicit automatic version eligibility and regression evidence. M60 #844: opt-in owned interpolation updates with executor snapshot proof and file identity guards.

package project

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	life "github.com/florianfinn/docklet-next/backend/internal/project/children/lifecycle"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
	"github.com/florianfinn/docklet-next/backend/pkg/utils/imageref"
	imageDTO "github.com/florianfinn/docklet-next/types/image"
	dto "github.com/florianfinn/docklet-next/types/updater"
	"go.getarcane.app/updater"
	"go.getarcane.app/updater/pkg/utils/tagpolicy"
	"go.yaml.in/yaml/v4"
)

func bindingFailure(service, reason string) *imageDTO.OperationError {
	problem := imageDTO.Failure("update.image-binding-unsupported", 409)
	scope := "project"
	if service != "" {
		scope = "service"
	}
	problem.Problem.Binding = &imageDTO.Binding{Scope: scope, Service: service, Reason: reason}
	return problem
}

// outsideFailure names an input as written in the Compose file. Resolved paths may
// carry interpolated values or host translations, so callers pass "" for them.
func outsideFailure(path string) *imageDTO.OperationError {
	problem := bindingFailure("", "outside-project")
	if len(path) <= 512 {
		problem.Problem.Binding.Path = path
	}
	return problem
}

func referenceBindingFailure(service, source string) *imageDTO.OperationError {
	if strings.Contains(source, "@") {
		return bindingFailure(service, "digest-pinned")
	}
	if strings.Contains(source, "$") {
		shape, variable, ok := classifyImageVariable(source)
		if !ok {
			return bindingFailure(service, "variable-shape")
		}
		problem := bindingFailure(service, "variable-reference")
		problem.Problem.Binding.Shape, problem.Problem.Binding.Variable = shape, variable
		return problem
	}
	return nil
}

// modelBindingFailure shares the same source predicates with the version writer;
// resolved Compose values alone cannot prove that a field is literal.
func modelBindingFailure(snapshot *life.Snapshot, service string) error {
	document, err := lifecyclePrimaryDocument(snapshot)
	if err != nil {
		return err
	}
	if err := modelBindingFailureIn(snapshot, document, service); err != nil {
		return err
	}
	refusals, global := lifecycleWriterRefusals(snapshot, []string{service})
	if global != nil {
		return global
	}
	if refusal := refusals[service]; refusal != nil {
		return refusal
	}
	return nil
}

// lifecyclePrimaryDocument parses the single authoritative Compose file once.
func lifecyclePrimaryDocument(snapshot *life.Snapshot) (*yaml.Node, error) {
	if snapshot == nil || snapshot.Model == nil {
		return nil, bindingFailure("", "unparsable")
	}
	if len(snapshot.Model.ComposeFiles) == 0 {
		return nil, bindingFailure("", "file-missing")
	}
	if len(snapshot.Model.ComposeFiles) != 1 {
		return nil, bindingFailure("", "multiple-compose-files")
	}
	primary := lifecyclePrimaryPath(snapshot)
	for _, file := range snapshot.Files {
		if file.Path != primary {
			continue
		}
		var document yaml.Node
		if yaml.Unmarshal(file.Content, &document) != nil || len(document.Content) != 1 {
			return nil, bindingFailure("", "unparsable")
		}
		return &document, nil
	}
	return nil, bindingFailure("", "file-missing")
}

// lifecyclePrimaryPath is the primary Compose file's slash path below the stack
// root, as captured in snapshot.Files; it may lie in a subfolder (#833).
func lifecyclePrimaryPath(snapshot *life.Snapshot) string {
	primary := snapshot.Model.ComposeFiles[0]
	if rel, err := filepath.Rel(projects.ModelStackRoot(snapshot.Model), primary); err == nil && filepath.IsLocal(rel) {
		return filepath.ToSlash(rel)
	}
	return filepath.Base(primary)
}

// modelBindingFailureIn applies the per-service source predicates to an already parsed document.
func modelBindingFailureIn(snapshot *life.Snapshot, document *yaml.Node, service string) error {
	svc, ok := snapshot.Model.Services[service]
	if !ok {
		return bindingFailure(service, "unparsable")
	}
	if svc.Build != nil {
		return bindingFailure(service, "build-service")
	}
	// A resolved digest pin wins over the raw source shape, so a rewrite never drops it.
	if strings.Contains(svc.Image, "@") {
		return bindingFailure(service, "digest-pinned")
	}
	services := lifecycleYAMLField(document.Content[0], "services", 0)
	node := lifecycleYAMLField(services, service, 0)
	image := lifecycleYAMLField(node, "image", 0)
	// The literal writer can distinguish a missing image from an ambiguous YAML path.
	if image == nil {
		return nil
	}
	if image.Kind == yaml.AliasNode {
		image = image.Alias
	}
	if failure := referenceBindingFailure(service, image.Value); failure != nil {
		binding := failure.Problem.Binding
		if binding.Reason == "variable-reference" {
			input := effectiveInterpolationSource(snapshot, image.Value, binding.Variable)
			if input.External {
				binding.Reason = "variable-external"
			} else {
				binding.Path = input.Path
			}
			for name := range snapshot.Model.Services {
				if name == service {
					continue
				}
				other := lifecycleYAMLField(lifecycleYAMLField(services, name, 0), "image", 0)
				if other != nil && other.Kind == yaml.AliasNode {
					other = other.Alias
				}
				if other != nil {
					tokens, _ := imageSubstitutions(other.Value)
					for _, token := range tokens {
						if token.variable == binding.Variable {
							binding.SharedWith = append(binding.SharedWith, name)
							break
						}
					}
				}
			}
			slices.Sort(binding.SharedWith)
			if len(binding.SharedWith) > 8 {
				// A saturated list is a sorted preview, never an exhaustive consumer list.
				binding.SharedWith = binding.SharedWith[:8]
			}
		}
		return failure
	}
	return nil
}

// ImageUpdateEligibility reads only saved model/filesystem inputs. It neither
// observes Docker nor contacts a registry, records a baseline, or writes files.
func (s *ProjectService) ImageUpdateEligibility(ctx context.Context, id string) (dto.UpdateEligibility, error) {
	result := dto.UpdateEligibility{Services: []dto.ServiceEligibility{}}
	p, err := s.GetProjectFromDatabaseByID(ctx, id)
	if err != nil || p == nil {
		return result, lifecycleFailure("update.target-not-found")
	}
	snapshot, err := s.lifecycleInputs(ctx, p)
	if err != nil {
		var problem *imageDTO.OperationError
		if errors.As(err, &problem) && problem.Problem.Binding != nil {
			result.Project = problem.Problem.Binding
			return result, nil
		}
		return result, err
	}
	// The env-write switch echoes this revision; it belongs to the snapshot the rows come from.
	result.SavedRevision = snapshot.SavedRevision
	if err := s.preflightLifecycleWrites(ctx, p, snapshot); err != nil {
		var problem *imageDTO.OperationError
		if errors.As(err, &problem) && problem.Problem.Binding != nil {
			result.Project = problem.Problem.Binding
			return result, nil
		}
		return result, err
	}
	names := make([]string, 0, len(snapshot.Model.Services))
	for name := range snapshot.Model.Services {
		names = append(names, name)
	}
	slices.Sort(names)
	document, err := lifecyclePrimaryDocument(snapshot)
	if err != nil {
		var problem *imageDTO.OperationError
		if !errors.As(err, &problem) {
			return result, err
		}
		result.Project = problem.Problem.Binding
		return result, nil
	}
	entries := make([]dto.ServiceEligibility, 0, len(names))
	candidates := make([]string, 0, len(names))
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		entry := dto.ServiceEligibility{Service: name, Eligible: true}
		svc := snapshot.Model.Services[name]
		if policy, err := tagpolicy.Resolve(svc.Image, updater.DefaultLabelPolicy().TagPolicy(svc.Labels)); err == nil {
			entry.Strategy, entry.PolicySource = policy.Strategy, "default"
			if imageref.HasExplicitUpdatePolicy(svc.Labels) {
				entry.PolicySource = "label"
			}
		}
		bindingErr := modelBindingFailureIn(snapshot, document, name)
		envEligible := false
		if bindingErr != nil && svc.Labels[envWriteLabel] == "true" {
			bindingErr = lifecycleEnvEligibility(snapshot, name, s.lifecycleEnvAutoInject(ctx))
			envEligible = bindingErr == nil
		}
		if err := bindingErr; err != nil {
			var problem *imageDTO.OperationError
			if !errors.As(err, &problem) {
				return result, err
			}
			entry.Eligible, entry.Binding = false, problem.Problem.Binding
		} else {
			if !envEligible {
				candidates = append(candidates, name)
			}
		}
		entries = append(entries, entry)
	}
	// The admission writer is the proof for the rest: one read-only check of the
	// document, then of each service alone (closing review M38-CL-R2-01, R3-01).
	if len(candidates) > 0 {
		refusals, document := lifecycleWriterRefusals(snapshot, candidates)
		if document != nil {
			result.Project = document.Problem.Binding
			return result, nil
		}
		for i := range entries {
			if refusal := refusals[entries[i].Service]; refusal != nil {
				entries[i].Eligible, entries[i].Binding = false, refusal.Problem.Binding
			}
		}
	}
	result.Services = entries
	return result, nil
}

// narrowableSource reports whether the scan reads the primary file as the loader
// does, so profiles and references may narrow it: a single YAML document, no
// alias or collection used as a mapping key, and no local tag such as !reset or
// !override, which Compose applies before merging. The walk is bounded.
func narrowableSource(source []byte, document *yaml.Node) bool {
	decoder := yaml.NewDecoder(bytes.NewReader(source))
	var first, second yaml.Node
	if decoder.Decode(&first) != nil || !errors.Is(decoder.Decode(&second), io.EOF) {
		return false
	}
	budget, stack := outsideScanBudget, []*yaml.Node{document}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if budget--; budget < 0 || node.Tag != "" && !strings.HasPrefix(node.ShortTag(), "!!") {
			return false
		}
		if node.Kind == yaml.AliasNode {
			continue
		}
		for i := 0; node.Kind == yaml.MappingNode && i < len(node.Content); i += 2 {
			if node.Content[i].Kind != yaml.ScalarNode {
				return false
			}
		}
		stack = append(stack, node.Content...)
	}
	return true
}

// outsideScanBudget and outsideScanDepth bound the raw-node walk of outsideBindingInput.
const (
	outsideScanBudget = 100000
	outsideScanDepth  = 64
)

// outsideMergeKey mirrors the YAML decoder's merge-key predicate: a scalar key
// tagged !!merge, which a plain unquoted "<<" resolves to.
func outsideMergeKey(key *yaml.Node) bool {
	return key.Kind == yaml.ScalarNode && key.ShortTag() == "!!merge"
}

// Compose rejects some external inputs before returning dependency metadata.
// Classify those literal paths before loading, without reading their contents.
// profiles is the loader's COMPOSE_PROFILES selection; narrow reports that the
// primary file alone is loaded, so profiles and references may narrow the scan.
// A document whose aliases exceed the walk's bounds is refused as unparsable.
// A literal env file outside the projects directory (as configured or resolved,
// roots), or a config or secret outside the stack directory, counts. Env files
// beside the stack are left to the capture, which resolves them as Compose does.
// Relative values resolve from base (the primary file's directory); stackPath is
// the containment boundary (the stack root, which may hold base as a subfolder).
func outsideBindingInput(document *yaml.Node, roots []string, base, stackPath string, profiles []string, narrow bool) (string, bool, error) {
	if !narrow {
		profiles = []string{"*"}
	}
	found := ""
	check := func(value string, envFile bool) bool {
		if value == "" || strings.Contains(value, "$") {
			return false
		}
		path := value
		if !filepath.IsAbs(path) {
			path = filepath.Join(base, path)
		}
		// A link alias of the projects directory is decided by the capture.
		inRoot := slices.ContainsFunc(roots, func(root string) bool {
			return lifecyclePathWithin(root, path) || envFile && lifecycleResolvesInside(root, path)
		})
		if !inRoot || !envFile && !lifecyclePathWithin(stackPath, path) {
			found = value
			return true
		}
		return false
	}
	outside := func(value string) bool { return check(value, true) }
	// The raw document is not validated yet: aliases may be cyclic or expand
	// exponentially, so a shared budget and a depth limit end the walk.
	budget, exhausted := outsideScanBudget, false
	step := func(depth int) bool {
		budget--
		exhausted = exhausted || budget < 0 || depth > outsideScanDepth
		return !exhausted
	}
	resolve := func(node *yaml.Node, depth int) *yaml.Node {
		for node != nil && node.Kind == yaml.AliasNode && step(depth) {
			node, depth = node.Alias, depth+1
		}
		if node != nil && node.Kind == yaml.AliasNode {
			return nil
		}
		return node
	}
	// entries visits a mapping's effective keys as the Compose YAML decoder
	// merges them: explicit keys first, then the sources of the last merge
	// directive in order; the first occurrence of a key wins. Every inspected
	// key and source is charged, and the walk stops as soon as it is exhausted.
	var entries func(node *yaml.Node, depth int, seen map[string]bool, visit func(string, *yaml.Node) bool) bool
	entries = func(node *yaml.Node, depth int, seen map[string]bool, visit func(string, *yaml.Node) bool) bool {
		node = resolve(node, depth)
		if node == nil || node.Kind != yaml.MappingNode || !step(depth) {
			return false
		}
		var directive *yaml.Node
		// Keys of this mapping yield only to keys of mappings that take precedence
		// (seen); repeated keys within it are all visited, and a field takes the
		// last one, as the decoder assigns them in order.
		local := map[string]bool{}
		for i := 0; i+1 < len(node.Content); i += 2 {
			if !step(depth) {
				return false
			}
			key := node.Content[i]
			if outsideMergeKey(key) {
				directive = node.Content[i+1]
				continue
			}
			// An alias key decodes to its anchored value, not to the anchor name; a
			// key that is no scalar is visited without taking part in precedence.
			if key = resolve(key, depth+1); key == nil {
				return false
			}
			name := ""
			if key.Kind == yaml.ScalarNode {
				if name = key.Value; seen[name] {
					continue
				}
				local[name] = true
			}
			if visit(name, node.Content[i+1]) {
				return true
			}
		}
		for name := range local {
			seen[name] = true
		}
		if directive == nil {
			return false
		}
		sources := []*yaml.Node{resolve(directive, depth+1)}
		if sources[0] != nil && sources[0].Kind == yaml.SequenceNode {
			sources = sources[0].Content
		}
		for _, source := range sources {
			if exhausted || !step(depth+1) || entries(source, depth+1, seen, visit) {
				return !exhausted
			}
		}
		return false
	}
	// fields returns every value of a key that wins precedence: repeated keys of
	// one mapping all count for path checks, as Compose rejects literal repeats.
	// field returns the last of them, the one the decoder keeps.
	fields := func(node *yaml.Node, key string, depth int) []*yaml.Node {
		var found []*yaml.Node
		entries(node, depth, map[string]bool{}, func(name string, candidate *yaml.Node) bool {
			if name == key {
				found = append(found, candidate)
			}
			return false
		})
		return found
	}
	last := func(values []*yaml.Node) *yaml.Node {
		if len(values) == 0 {
			return nil
		}
		return values[len(values)-1]
	}
	field := func(node *yaml.Node, key string, depth int) *yaml.Node {
		return last(fields(node, key, depth))
	}
	// collect walks a mapping once and returns the winning values of every key,
	// so the lookups on one service or mount entry share one bounded walk.
	collect := func(node *yaml.Node, depth int) map[string][]*yaml.Node {
		found := map[string][]*yaml.Node{}
		entries(node, depth, map[string]bool{}, func(name string, candidate *yaml.Node) bool {
			if name != "" {
				found[name] = append(found[name], candidate)
			}
			return false
		})
		return found
	}
	// active mirrors compose-go's profile selection: a service without profiles,
	// or naming an active profile while "*" or that profile is active, is loaded.
	// A value the scan cannot read literally counts as active: interpolation,
	// non-string entries and tags such as !reset or !override that Compose
	// processes before selecting profiles.
	active := func(service map[string][]*yaml.Node) bool {
		declared := resolve(last(service["profiles"]), 2)
		if declared == nil || declared.ShortTag() != "!!seq" || len(declared.Content) == 0 {
			return true
		}
		for _, entry := range declared.Content {
			entry = resolve(entry, 3)
			if entry == nil || !step(3) || entry.ShortTag() != "!!str" || strings.Contains(entry.Value, "$") ||
				slices.Contains(profiles, "*") || slices.Contains(profiles, entry.Value) {
				return true
			}
		}
		return false
	}
	// Compose keeps only the configs and secrets that loaded services reference
	// (service configs and secrets, build secrets). references records them for
	// one service and reports false when an entry cannot be read literally; then
	// every definition counts.
	used := map[string]map[string]bool{"configs": {}, "secrets": {}}
	references := func(service map[string][]*yaml.Node) bool {
		lists := []struct {
			kind string
			node *yaml.Node
		}{{"configs", last(service["configs"])}, {"secrets", last(service["secrets"])}}
		if build := resolve(last(service["build"]), 2); build != nil && build.ShortTag() != "!!str" {
			if build.ShortTag() != "!!map" {
				return false
			}
			lists = append(lists, struct {
				kind string
				node *yaml.Node
			}{"secrets", field(build, "secrets", 3)})
		}
		literal := func(node *yaml.Node) bool {
			return node != nil && node.ShortTag() == "!!str" && !strings.Contains(node.Value, "$")
		}
		for i, list := range lists {
			node := resolve(list.node, 3)
			if node == nil {
				continue
			}
			if node.ShortTag() != "!!seq" {
				return false
			}
			// Service mounts are unique by target and the last entry wins (Compose's
			// EnforceUnicity); build secrets are not deduplicated.
			mounts, order := map[string]string{}, []string{}
			for j, entry := range node.Content {
				entry = resolve(entry, 4)
				if entry == nil || !step(4) {
					return false
				}
				source, target := entry, (*yaml.Node)(nil)
				if entry.ShortTag() == "!!map" {
					mount := collect(entry, 5)
					source, target = resolve(last(mount["source"]), 5), resolve(last(mount["target"]), 5)
				}
				if !literal(source) || target != nil && !literal(target) {
					return false
				}
				key := strconv.Itoa(j)
				if i < 2 {
					// Default targets: /<name> for configs, /run/secrets/<name> for secrets.
					key = "/" + source.Value
					if list.kind != "configs" {
						key = "/run/" + list.kind + key
					}
					if target != nil {
						key = target.Value
					}
				}
				if _, seen := mounts[key]; !seen {
					order = append(order, key)
				}
				mounts[key] = source.Value
			}
			for _, key := range order {
				used[list.kind][mounts[key]] = true
			}
		}
		return true
	}
	all := !narrow
	var values func(*yaml.Node, int) bool
	values = func(node *yaml.Node, depth int) bool {
		node = resolve(node, depth)
		if node == nil || !step(depth) {
			return false
		}
		switch node.Kind {
		case yaml.ScalarNode:
			return outside(node.Value)
		case yaml.MappingNode:
			for _, path := range fields(node, "path", depth+1) {
				if exhausted || values(path, depth+1) {
					return !exhausted
				}
			}
			return false
		}
		for _, child := range node.Content {
			if exhausted || values(child, depth+1) {
				return !exhausted
			}
		}
		return false
	}
	if len(document.Content) == 1 {
		// Compose applies env_file only per active service, including keys merged
		// in through anchors; unused extension blocks such as x-* are never read.
		for _, services := range fields(document.Content[0], "services", 0) {
			if entries(services, 1, map[string]bool{}, func(_ string, node *yaml.Node) bool {
				// A service the scan cannot read as a plain mapping (a tag such as
				// !override, or no mapping) is active and its references are unknown.
				node = resolve(node, 2)
				plain := node != nil && node.ShortTag() == "!!map"
				service := collect(node, 2)
				if plain && !active(service) {
					return false
				}
				for _, files := range service["env_file"] {
					if exhausted || values(files, 2) {
						return !exhausted
					}
				}
				if !plain {
					all = true
				} else if !all {
					all = !references(service)
				}
				return false
			}) {
				return found, true, nil
			}
			if exhausted {
				return "", false, bindingFailure("", "unparsable")
			}
		}
		// A lookup can exhaust the walk before it yields any value.
		if exhausted {
			return "", false, bindingFailure("", "unparsable")
		}
		// Top-level configs and secrets count only when an active service uses them.
		for _, kind := range []string{"configs", "secrets"} {
			for _, definitions := range fields(document.Content[0], kind, 0) {
				if entries(definitions, 1, map[string]bool{}, func(name string, definition *yaml.Node) bool {
					if !all && !used[kind][name] {
						return false
					}
					for _, file := range fields(definition, "file", 2) {
						if file = resolve(file, 2); file != nil && file.Kind == yaml.ScalarNode && check(file.Value, false) {
							return true
						}
					}
					return false
				}) {
					return found, true, nil
				}
				if exhausted {
					return "", false, bindingFailure("", "unparsable")
				}
			}
			if exhausted {
				return "", false, bindingFailure("", "unparsable")
			}
		}
	}
	return "", false, nil
}
