// Source: getarcaneapp/arcane/backend/internal/project/children/update/service.go
// Revision: 095cb778daba1034e2a39961199e712a75d4ba29
// Retrieved: 2026-10-13
// License: BSD-3-Clause
// Deviations: Local module namespace; functional cut: removed GitOps and saved Git repositories. M38 #594: document and
// per-service image source checks split into a shared read-only validator with service-scoped errors.
// M63 #880: validate the image edit path and prove splices against a scratch parse.

// Package update owns project content updates: compose image edits and the
// rename journal that makes project renames recoverable.
package update

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/compose-spec/compose-go/v2/types"
	tagchecks "github.com/florianfinn/docklet-next/backend/internal/imageupdate/children/tags"
	"github.com/florianfinn/docklet-next/types/containerregistry"
	"github.com/florianfinn/docklet-next/types/project"
	"github.com/florianfinn/docklet-next/types/volume"
	"github.com/moby/moby/client"
	"go.getarcane.app/acfs"
	acfstypes "go.getarcane.app/acfs/types"
	"go.getarcane.app/updater"
	"go.getarcane.app/updater/pkg/utils/tagpolicy"
	"go.getarcane.app/updater/refs"
	updatertypes "go.getarcane.app/updater/types"
	"go.yaml.in/yaml/v4"

	"github.com/florianfinn/docklet-next/backend/internal/common"
	"github.com/florianfinn/docklet-next/backend/internal/docker"
	"github.com/florianfinn/docklet-next/backend/internal/kv"
	"github.com/florianfinn/docklet-next/backend/internal/registry"
	"github.com/florianfinn/docklet-next/backend/pkg/projects"
)

// Service edits project Compose sources for image updates and persists
// rename journals in the KV store. Project rows stay with the parent, which
// supplies their state through callbacks.
type Service struct {
	kv              *kv.KVService
	dockerService   *docker.DockerClientService
	registryService *registry.ContainerRegistryService
	credentials     func(ctx context.Context) ([]containerregistry.Credential, error)
	projectState    func(ctx context.Context, projectID string) (name, path string, found bool, err error)
	restoreState    func(ctx context.Context, journal *project.RenameJournal) error
	commitState     func(ctx context.Context, journal *project.RenameJournal) error
}

func New(
	kvService *kv.KVService,
	dockerService *docker.DockerClientService,
	registryService *registry.ContainerRegistryService,
	credentials func(ctx context.Context) ([]containerregistry.Credential, error),
	projectState func(ctx context.Context, projectID string) (name, path string, found bool, err error),
	restoreState, commitState func(ctx context.Context, journal *project.RenameJournal) error,
) *Service {
	return &Service{
		kv:              kvService,
		dockerService:   dockerService,
		registryService: registryService,
		credentials:     credentials,
		projectState:    projectState,
		restoreState:    restoreState,
		commitState:     commitState,
	}
}

// SyncState holds the paths an in-flight rename protects from filesystem sync.
type SyncState struct {
	SkipDiscoveredPaths map[string]struct{}
	ProtectSeenPaths    map[string]struct{}
}

// composeImageEdit is an image scalar's source byte span and its replacement text.
type composeImageEdit struct {
	start, end int
	text       []byte
	node       *yaml.Node
	value      string
	service    string
}

// SyncState collects the paths pending renames protect during filesystem sync.
func (s *Service) SyncState(ctx context.Context) SyncState {
	state := SyncState{
		SkipDiscoveredPaths: make(map[string]struct{}),
		ProtectSeenPaths:    make(map[string]struct{}),
	}
	if s == nil || s.kv == nil {
		return state
	}

	entries, err := s.kv.ListByPrefix(ctx, project.RenameJournalKeyPrefix)
	if err != nil {
		slog.WarnContext(ctx, "failed to list project rename journals during filesystem sync", "error", err)
		return state
	}

	for _, entry := range entries {
		var journal project.RenameJournal
		if unmarshalErr := json.Unmarshal([]byte(entry.Value), &journal); unmarshalErr != nil {
			slog.WarnContext(ctx, "failed to decode project rename journal during filesystem sync", "key", entry.Key, "error", unmarshalErr)
			continue
		}
		if !projects.RenameJournalFilesystemSyncPending(journal.Phase) {
			continue
		}
		if oldPath := strings.TrimSpace(journal.OldPath); oldPath != "" {
			state.ProtectSeenPaths[filepath.Clean(oldPath)] = struct{}{}
		}
		if newPath := strings.TrimSpace(journal.NewPath); newPath != "" {
			state.SkipDiscoveredPaths[filepath.Clean(newPath)] = struct{}{}
		}
	}

	return state
}

// Prepare builds the journal for renaming a project, or nil when the name
// does not change.
func (s *Service) Prepare(projectID, oldName, oldPath string, oldDirName, name *string, projectsDirectory string, migration volume.Migration) *project.RenameJournal {
	if s == nil || s.kv == nil || name == nil {
		return nil
	}

	newName := strings.TrimSpace(*name)
	if newName == "" || oldName == newName {
		return nil
	}

	newDirName := strings.TrimSpace(projects.SanitizeProjectName(newName))
	if newDirName == "" || strings.Trim(newDirName, "_") == "" {
		return nil
	}

	journal := &project.RenameJournal{
		ProjectID:  projectID,
		OldName:    oldName,
		NewName:    newName,
		OldPath:    filepath.Clean(oldPath),
		NewPath:    filepath.Clean(filepath.Join(projectsDirectory, newDirName)),
		NewDirName: newDirName,
		Phase:      project.RenameJournalPhaseStarted,
	}
	if oldDirName != nil {
		journal.OldDirName = new(*oldDirName)
	}

	if source, ok := migration.(volume.JournalSource); ok {
		journal.Volumes = source.JournalVolumes()
	}

	return journal
}

// WriteJournal stores the journal at the given phase.
func (s *Service) WriteJournal(ctx context.Context, journal *project.RenameJournal, phase string) error {
	if s == nil || s.kv == nil || journal == nil {
		return nil
	}
	journal.Phase = phase
	journal.UpdatedAt = time.Now().UTC()

	payload, err := json.Marshal(journal)
	if err != nil {
		return fmt.Errorf("marshal project rename journal: %w", err)
	}

	if setErr := s.kv.Set(ctx, project.RenameJournalKeyPrefix+journal.ProjectID, string(payload)); setErr != nil {
		return fmt.Errorf("write project rename journal: %w", setErr)
	}
	return nil
}

func (s *Service) clearJournal(ctx context.Context, projectID string) error {
	if s == nil || s.kv == nil || strings.TrimSpace(projectID) == "" {
		return nil
	}
	return s.kv.Delete(ctx, project.RenameJournalKeyPrefix+projectID)
}

func (s *Service) writeRollbackCleanup(ctx context.Context, journal *project.RenameJournal) error {
	if s == nil || s.kv == nil || journal == nil || strings.TrimSpace(journal.ProjectID) == "" || len(journal.Volumes) == 0 {
		return nil
	}

	cleanup := project.RenameRollbackCleanup{
		ProjectID: journal.ProjectID,
		OldName:   journal.OldName,
		OldPath:   filepath.Clean(journal.OldPath),
		NewName:   journal.NewName,
		NewPath:   filepath.Clean(journal.NewPath),
		Volumes:   journal.Volumes,
		UpdatedAt: time.Now().UTC(),
	}
	payload, err := json.Marshal(cleanup)
	if err != nil {
		return fmt.Errorf("marshal project rename rollback cleanup: %w", err)
	}
	if setErr := s.kv.Set(ctx, project.RenameRollbackCleanupKeyPrefix+journal.ProjectID, string(payload)); setErr != nil {
		return fmt.Errorf("write project rename rollback cleanup: %w", setErr)
	}
	return nil
}

func (s *Service) clearRollbackCleanup(ctx context.Context, projectID string) error {
	if s == nil || s.kv == nil || strings.TrimSpace(projectID) == "" {
		return nil
	}
	return s.kv.Delete(ctx, project.RenameRollbackCleanupKeyPrefix+projectID)
}

// RecoverAll replays every pending rename journal and rollback cleanup.
func (s *Service) RecoverAll(ctx context.Context) error {
	if s == nil || s.kv == nil {
		return nil
	}

	entries, err := s.kv.ListByPrefix(ctx, project.RenameJournalKeyPrefix)
	if err != nil {
		return err
	}

	var recoverErr error
	for _, entry := range entries {
		var journal project.RenameJournal
		if unmarshalErr := json.Unmarshal([]byte(entry.Value), &journal); unmarshalErr != nil {
			recoverErr = errors.Join(recoverErr, fmt.Errorf("decode project rename journal %s: %w", entry.Key, unmarshalErr))
			continue
		}
		if journalErr := s.recoverJournal(ctx, &journal); journalErr != nil {
			recoverErr = errors.Join(recoverErr, fmt.Errorf("recover project rename journal %s: %w", entry.Key, journalErr))
		}
	}

	cleanups, err := s.kv.ListByPrefix(ctx, project.RenameRollbackCleanupKeyPrefix)
	if err != nil {
		return errors.Join(recoverErr, err)
	}
	for _, entry := range cleanups {
		var cleanup project.RenameRollbackCleanup
		if unmarshalErr := json.Unmarshal([]byte(entry.Value), &cleanup); unmarshalErr != nil {
			recoverErr = errors.Join(recoverErr, fmt.Errorf("decode project rename rollback cleanup %s: %w", entry.Key, unmarshalErr))
			continue
		}
		if cleanupErr := s.recoverRollbackCleanup(ctx, &cleanup); cleanupErr != nil {
			recoverErr = errors.Join(recoverErr, fmt.Errorf("recover project rename rollback cleanup %s: %w", entry.Key, cleanupErr))
		}
	}
	return recoverErr
}

// RecoverProject replays one project's pending rename journal.
func (s *Service) RecoverProject(ctx context.Context, projectID string) error {
	journal, err := s.PendingJournal(ctx, projectID)
	if err != nil || journal == nil {
		return err
	}
	return s.recoverJournal(ctx, journal)
}

// PendingJournal returns the journal of an unfinished rename, or nil.
func (s *Service) PendingJournal(ctx context.Context, projectID string) (*project.RenameJournal, error) {
	if s == nil || s.kv == nil || strings.TrimSpace(projectID) == "" {
		return nil, nil
	}
	raw, ok, err := s.kv.Get(ctx, project.RenameJournalKeyPrefix+projectID)
	if err != nil || !ok {
		return nil, err
	}
	var journal project.RenameJournal
	if unmarshalErr := json.Unmarshal([]byte(raw), &journal); unmarshalErr != nil {
		return nil, fmt.Errorf("decode project rename journal: %w", unmarshalErr)
	}
	return &journal, nil
}

func (s *Service) recoverJournal(ctx context.Context, journal *project.RenameJournal) error {
	if s == nil || journal == nil || strings.TrimSpace(journal.ProjectID) == "" {
		return nil
	}

	name, path, found, stateErr := s.projectState(ctx, journal.ProjectID)
	if stateErr != nil {
		return fmt.Errorf("load project for rename recovery: %w", stateErr)
	}

	// A folder that already had the new name proves nothing: treating it as committed would remove the
	// source volumes of a rename that never reached the project row.
	oldPath, newPath := filepath.Clean(journal.OldPath), filepath.Clean(journal.NewPath)
	projectCommitted := found && (name == journal.NewName || oldPath != newPath && filepath.Clean(path) == newPath)
	return projects.RecoverRenameJournal(ctx, journal, projectCommitted, s.Operations())
}

func (s *Service) recoverRollbackCleanup(ctx context.Context, cleanup *project.RenameRollbackCleanup) error {
	if s == nil || cleanup == nil || strings.TrimSpace(cleanup.ProjectID) == "" {
		return nil
	}
	if len(cleanup.Volumes) == 0 {
		return s.clearRollbackCleanup(ctx, cleanup.ProjectID)
	}

	name, path, found, stateErr := s.projectState(ctx, cleanup.ProjectID)
	if stateErr != nil {
		return fmt.Errorf("load project for rename rollback cleanup: %w", stateErr)
	}
	if !found {
		slog.WarnContext(ctx, "clearing project rename rollback cleanup because project no longer exists", "projectId", cleanup.ProjectID)
		return s.clearRollbackCleanup(ctx, cleanup.ProjectID)
	}

	if name != cleanup.OldName || filepath.Clean(path) != filepath.Clean(cleanup.OldPath) {
		slog.WarnContext(ctx, "clearing project rename rollback cleanup because project state changed", "projectId", cleanup.ProjectID, "projectName", name, "projectPath", path)
		return s.clearRollbackCleanup(ctx, cleanup.ProjectID)
	}

	return projects.CleanupRenameRollbackTargets(ctx, cleanup, s.Operations())
}

func (s *Service) dockerClient(ctx context.Context, dockerRequired bool) (*client.Client, error) {
	if !dockerRequired {
		return nil, nil
	}
	if s.dockerService == nil {
		return nil, errors.New("docker service unavailable")
	}

	dockerClient, err := s.dockerService.GetClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to Docker: %w", err)
	}

	return dockerClient, nil
}

// Operations exposes journal persistence to the shared rename engine.
func (s *Service) Operations() project.RenameRecoveryOperations {
	return project.RenameRecoveryOperations{
		Docker:               s.dockerClient,
		WriteJournal:         s.WriteJournal,
		ClearJournal:         s.clearJournal,
		ClearRollbackCleanup: s.clearRollbackCleanup,
		WriteRollbackCleanup: s.writeRollbackCleanup,
		RestoreState:         s.restoreState,
		CommitState:          s.commitState,
	}
}

func PersistProjectServiceImages(ctx context.Context, projectPath, logical string, original, updated []byte) error {
	entry, err := (acfs.Root{Path: projectPath}).Stat(ctx, logical, acfstypes.StatOptions{})
	if err != nil {
		return fmt.Errorf("inspect Compose source: %w", err)
	}
	if entry.IsSymlink {
		return fmt.Errorf("tag updates refuse a symlinked Compose source: %s", filepath.Base(logical))
	}
	current, err := (acfs.Root{Path: projectPath}).ReadFile(ctx, logical)
	if err != nil {
		return fmt.Errorf("recheck Compose source: %w", err)
	}
	if !bytes.Equal(current, original) {
		return errors.New("Compose source changed during the image update; check updates again") //nolint:staticcheck // Preserve the existing error message.
	}
	if writeErr := (acfs.Root{Path: projectPath}).Write(ctx, logical, updated, acfs.WriteOptions{Mode: os.FileMode(entry.UnixMode).Perm()}); writeErr != nil {
		return fmt.Errorf("persist Compose image changes: %w", writeErr)
	}
	return nil
}

func composeImageField(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if field := node.Content[i]; field.Kind == yaml.ScalarNode && field.Tag == "!!str" && field.Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

// ServiceSourceError is a refusal that concerns only one service's image source;
// other errors of the writer refuse the whole document.
type ServiceSourceError struct {
	Service string
	Reason  string
	Err     error
}

func (e *ServiceSourceError) Error() string { return e.Err.Error() }
func (e *ServiceSourceError) Unwrap() error { return e.Err }

func decodeImageUpdateDocument(source []byte) (*yaml.Node, error) {
	var document yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(source))
	if err := decoder.Decode(&document); err != nil {
		return nil, fmt.Errorf("parse Compose source: %w", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("tag updates require a single YAML document")
	}
	if len(document.Content) != 1 {
		return nil, errors.New("Compose source must contain a mapping") //nolint:staticcheck // Preserve the existing error message.
	}
	return document.Content[0], nil
}

type imageUpdateSource struct {
	root, services *yaml.Node
	aliased        map[*yaml.Node]bool
}

// parseImageUpdateSource applies the document-wide rules and indexes alias
// targets without expanding aliases, including recursive references.
func parseImageUpdateSource(source []byte) (imageUpdateSource, error) {
	root, err := decodeImageUpdateDocument(source)
	if err != nil {
		return imageUpdateSource{}, err
	}
	if composeImageField(root, "include") != nil {
		return imageUpdateSource{}, errors.New("tag updates do not rewrite Compose includes; update their source manually")
	}
	services := composeImageField(root, "services")
	switch {
	case services != nil && (services.Kind == yaml.MappingNode || services.Kind == yaml.AliasNode):
	case services == nil && root.Kind == yaml.MappingNode && imagePathMappingError(root) != nil:
		// A merge or ambiguous key could supply the services mapping. Refuse per service.
	default:
		return imageUpdateSource{}, errors.New("Compose source has no services mapping") //nolint:staticcheck // Preserve the existing error message.
	}
	parsed := imageUpdateSource{root: root, services: services, aliased: map[*yaml.Node]bool{}}
	collectImageAliasTargets(root, parsed.aliased)
	return parsed, nil
}

func collectImageAliasTargets(node *yaml.Node, targets map[*yaml.Node]bool) {
	if node.Kind == yaml.AliasNode {
		targets[node.Alias] = true
	}
	for _, child := range node.Content {
		collectImageAliasTargets(child, targets)
	}
}

func imagePathMappingError(node *yaml.Node) error {
	if node == nil {
		return nil
	}
	if node.Kind == yaml.AliasNode {
		return errors.New("tag updates do not rewrite an aliased image path")
	}
	if node.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Value == "<<" || key.Tag == "!!merge" {
				return errors.New("tag updates do not rewrite an image path containing a YAML merge")
			}
			if key.Kind != yaml.ScalarNode {
				return errors.New("tag updates require explicit scalar keys on the image path")
			}
		}
	}
	return nil
}

func (parsed imageUpdateSource) imageNode(name string) (*yaml.Node, error) {
	service := composeImageField(parsed.services, name)
	for _, mapping := range []*yaml.Node{parsed.root, parsed.services, service} {
		if err := imagePathMappingError(mapping); err != nil {
			return nil, err
		}
		if parsed.aliased[mapping] {
			return nil, errors.New("tag updates do not rewrite an image shared through an alias to an enclosing mapping")
		}
	}
	image := composeImageField(service, "image")
	if image != nil {
		switch {
		case image.Kind == yaml.AliasNode:
			return nil, errors.New("tag updates do not rewrite an aliased image")
		case parsed.aliased[image]:
			return nil, errors.New("tag updates do not rewrite an image referenced by an alias")
		case image.Anchor != "":
			return nil, errors.New("tag updates do not rewrite an anchored image")
		}
	}
	return image, nil
}

// serviceImageEdit applies the per-service rules and prepares the in-place edit of one image scalar.
func serviceImageEdit(source []byte, parsed imageUpdateSource, effective *types.Project, name string, change updatertypes.ServiceImageChange) (composeImageEdit, error) {
	fail := func(err error) (composeImageEdit, error) {
		return composeImageEdit{}, &ServiceSourceError{Service: name, Reason: "unparsable", Err: err}
	}
	service, ok := effective.Services[name]
	if !ok {
		return fail(fmt.Errorf("service %s is not active in the Compose project", name))
	}
	expected, target := refs.NormalizeImageUpdateRef(change.ExpectedRef), refs.NormalizeImageUpdateRef(change.TargetRef)
	if expected == "" || target == "" || refs.IsImageIDLikeReference(change.ExpectedRef) || refs.IsImageIDLikeReference(change.TargetRef) {
		return fail(fmt.Errorf("service %s requires mutable image references", name))
	}
	if refs.NormalizeImageUpdateRef(service.Image) != expected && refs.NormalizeImageUpdateRef(service.Image) != target {
		return fail(fmt.Errorf("service %s image changed since update check: expected %s, found %s", name, change.ExpectedRef, service.Image))
	}
	if composeImageField(composeImageField(parsed.services, name), "extends") != nil {
		return composeImageEdit{}, &ServiceSourceError{Service: name, Reason: "include-extends", Err: fmt.Errorf("tag updates do not rewrite extended service %s; update its source manually", name)}
	}
	image, err := parsed.imageNode(name)
	if err != nil {
		return composeImageEdit{}, &ServiceSourceError{Service: name, Reason: "shared-image-anchor", Err: err}
	}
	if image == nil || image.Kind != yaml.ScalarNode || image.Tag != "!!str" {
		return fail(fmt.Errorf("service %s requires an explicit image scalar in the authoritative Compose file", name))
	}
	if !strings.Contains(image.Value, "$") && refs.NormalizeImageUpdateRef(image.Value) != expected && refs.NormalizeImageUpdateRef(image.Value) != target {
		return fail(fmt.Errorf("service %s source image changed since Compose was loaded", name))
	}
	edit, err := composeImageSourceEdit(source, image, refs.PreserveConfiguredRef(service.Image, change.TargetRef))
	if err != nil {
		return fail(fmt.Errorf("service %s: %w", name, err))
	}
	edit.service = name
	return edit, nil
}

// ValidateProjectServiceImages is the writer's read-only check. Check the
// non-refused edits together to avoid reparsing the document for every service.
// If the scratch check fails, try each edit on its own to keep refusals scoped.
func ValidateProjectServiceImages(source []byte, effective *types.Project, changes map[string]updatertypes.ServiceImageChange) (map[string]error, error) {
	parsed, err := parseImageUpdateSource(source)
	if err != nil {
		return nil, err
	}
	refusals := map[string]error{}
	edits := make([]composeImageEdit, 0, len(changes))
	for name, change := range changes {
		edit, err := serviceImageEdit(source, parsed, effective, name, change)
		if err != nil {
			refusals[name] = err
			continue
		}
		edits = append(edits, edit)
	}
	if _, err := applyImageEdits(source, parsed.root, edits); err != nil {
		for _, edit := range edits {
			if _, err := applyImageEdits(source, parsed.root, []composeImageEdit{edit}); err != nil {
				refusals[edit.service] = &ServiceSourceError{Service: edit.service, Reason: "unparsable", Err: err}
			}
		}
	}
	return refusals, nil
}

func PrepareProjectServiceImages(source []byte, effective *types.Project, changes map[string]updatertypes.ServiceImageChange) ([]byte, []string, error) {
	parsed, err := parseImageUpdateSource(source)
	if err != nil {
		return nil, nil, err
	}
	serviceNames := slices.Sorted(maps.Keys(changes))
	edits := make([]composeImageEdit, 0, len(changes))
	for _, name := range serviceNames {
		edit, err := serviceImageEdit(source, parsed, effective, name, changes[name])
		if err != nil {
			return nil, nil, err
		}
		edits = append(edits, edit)
	}
	updated, err := applyImageEdits(source, parsed.root, edits)
	if err != nil {
		if len(edits) == 1 {
			return nil, nil, &ServiceSourceError{Service: edits[0].service, Reason: "unparsable", Err: err}
		}
		for _, edit := range edits {
			if _, err := applyImageEdits(source, parsed.root, []composeImageEdit{edit}); err != nil {
				return nil, nil, &ServiceSourceError{Service: edit.service, Reason: "unparsable", Err: err}
			}
		}
		return nil, nil, err
	}
	return updated, serviceNames, nil
}

func applyImageEdits(source []byte, root *yaml.Node, edits []composeImageEdit) ([]byte, error) {
	// Splice from the end so earlier spans keep their offsets.
	slices.SortFunc(edits, func(a, b composeImageEdit) int { return b.start - a.start })
	updated := slices.Clone(source)
	expected := make(map[*yaml.Node]string, len(edits))
	end := len(source)
	for _, edit := range edits {
		if edit.end > end {
			return nil, errors.New("image scalar source spans overlap")
		}
		end = edit.start
		if !bytes.Equal(source[edit.start:edit.end], edit.text) {
			updated = slices.Concat(updated[:edit.start], edit.text, updated[edit.end:])
		}
		expected[edit.node] = edit.value
	}
	if bytes.Equal(updated, source) {
		return updated, nil
	}
	actual, err := decodeImageUpdateDocument(updated)
	if err != nil || !sameImageUpdateModel(root, actual, expected, map[*yaml.Node]*yaml.Node{}) {
		return nil, errors.New("image edits did not preserve the expected Compose source model")
	}
	return updated, nil
}

// Compare the parsed YAML without expanding aliases or consulting runtime
// interpolation inputs. Alias targets must still refer to the same tree nodes.
func sameImageUpdateModel(before, after *yaml.Node, expected map[*yaml.Node]string, anchors map[*yaml.Node]*yaml.Node) bool {
	value, edited := expected[before]
	if !edited {
		value = before.Value
	}
	if before.Kind != after.Kind || before.Tag != after.Tag || value != after.Value ||
		before.Anchor != after.Anchor || len(before.Content) != len(after.Content) {
		return false
	}
	if before.Anchor != "" {
		anchors[before] = after
	}
	if before.Kind == yaml.AliasNode && anchors[before.Alias] != after.Alias {
		return false
	}
	for i, child := range before.Content {
		if !sameImageUpdateModel(child, after.Content[i], expected, anchors) {
			return false
		}
	}
	return true
}

// composeImageSourceEdit finds an image scalar's single-line source span using YAML's line-break rules
// and renders the target in the scalar's original style.
func composeImageSourceEdit(source []byte, node *yaml.Node, target string) (composeImageEdit, error) {
	const lineBreaks = "\r\n\u0085\u2028\u2029"
	edit := composeImageEdit{start: len(source) - len(bytes.TrimPrefix(source, []byte("\xEF\xBB\xBF"))), node: node, value: target}
	for line, column := 1, 1; line < node.Line || (line == node.Line && column < node.Column); column++ {
		if edit.start >= len(source) {
			return edit, errors.New("image scalar position is outside the Compose source")
		}
		r, size := utf8.DecodeRune(source[edit.start:])
		edit.start += size
		if r == '\r' && bytes.HasPrefix(source[edit.start:], []byte("\n")) {
			edit.start++
		}
		if strings.ContainsRune(lineBreaks, r) {
			line, column = line+1, 0
		}
	}
	// The shortest same-line span that decodes to the parsed value is the scalar's source text, including tags and escapes.
	found := false
	for edit.end = edit.start; !found && edit.end < len(source); {
		r, size := utf8.DecodeRune(source[edit.end:])
		if strings.ContainsRune(lineBreaks, r) {
			break
		}
		edit.end += size
		var decoded string
		found = yaml.Unmarshal(source[edit.start:edit.end], &decoded) == nil && decoded == node.Value
	}
	if !found {
		return edit, errors.New("tag updates require a single-line image scalar")
	}
	text, err := yaml.Marshal(&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: node.Style, Value: target})
	edit.text = bytes.TrimSuffix(text, []byte("\n"))
	if err != nil || bytes.ContainsAny(edit.text, "\r\n") {
		return edit, fmt.Errorf("image %s cannot be written as a single-line scalar", target)
	}
	return edit, nil
}

// EnsureProjectEnvReadable rejects operator-driven file writes into a project
// whose .env exists but cannot be read by the runtime user.
func EnsureProjectEnvReadable(ctx context.Context, projectsDirectory, projectPath string) error {
	cfgErr := projects.CheckProjectEnvAccess(ctx, projectsDirectory, projectPath)
	if cfgErr == nil || !cfgErr.BlocksOperations {
		return nil
	}
	slog.WarnContext(ctx, "Project .env is not readable by the runtime user", "path", cfgErr.Path, "uid", cfgErr.UID, "gid", cfgErr.GID)
	return common.NewProjectEnvUnreadable(cfgErr.UID, cfgErr.GID)
}

// ImageChanges discovers newer image tags allowed by each service's update
// policy.
func (s *Service) ImageChanges(ctx context.Context, effective *types.Project) (map[string]updatertypes.ServiceImageChange, error) {
	policy := updater.DefaultLabelPolicy()
	changes := make(map[string]updatertypes.ServiceImageChange)
	for _, key := range effective.ServiceNames() {
		service := effective.Services[key]
		name := service.Name
		configuredPolicy := policy.TagPolicy(service.Labels)
		if service.Build != nil && (configuredPolicy.Strategy == "" || configuredPolicy.Strategy == "auto") && configuredPolicy.Constraint == "" && configuredPolicy.TagPattern == "" {
			continue
		}
		immutable := refs.IsDigestPinnedReference(service.Image) || refs.IsImageIDLikeReference(service.Image)
		if configuredPolicy.Strategy == "tag" && immutable {
			return nil, fmt.Errorf("service %s has an immutable image reference", name)
		}
		tagPolicy, err := tagpolicy.Resolve(service.Image, configuredPolicy)
		if err != nil {
			return nil, fmt.Errorf("resolve service %s update policy: %w", name, err)
		}
		if tagPolicy.Strategy == "digest" {
			continue
		}
		switch {
		case policy.IsUpdateDisabled(service.Labels):
			return nil, fmt.Errorf("updates are disabled for service %s", name)
		case service.Build != nil:
			return nil, fmt.Errorf("tag discovery is unsupported for locally built service %s", name)
		case immutable:
			return nil, fmt.Errorf("service %s has an immutable image reference", name)
		}
		parsed, err := refs.NormalizeReference(service.Image)
		if err != nil {
			return nil, fmt.Errorf("parse service %s image: %w", name, err)
		}
		if s.registryService == nil {
			return nil, errors.New("registry service unavailable for tag updates")
		}
		credentials, err := s.credentials(ctx)
		if err != nil {
			return nil, err
		}
		tags, err := s.registryService.ListImageTags(ctx, service.Image, credentials)
		if err != nil {
			return nil, fmt.Errorf("list service %s image tags: %w", name, err)
		}
		selected, err := updater.SelectTagCandidate(ctx, parsed.Tag, tags, tagPolicy, func(ctx context.Context, tag string) (bool, error) {
			cli, err := s.dockerClient(ctx, true)
			if err != nil {
				return false, err
			}
			return tagchecks.AcceptTag(ctx, cli, s.registryService, service.Image, parsed.RegistryHost+"/"+parsed.Repository+":"+tag, service.Platform, credentials)
		})
		if err != nil {
			return nil, fmt.Errorf("select service %s image tag: %w", name, err)
		}
		if selected != parsed.Tag {
			changes[key] = updatertypes.ServiceImageChange{ExpectedRef: service.Image, TargetRef: parsed.RegistryHost + "/" + parsed.Repository + ":" + selected}
		}
	}
	return changes, nil
}

// ApplyImageChanges rewrites the image fields of the single authoritative
// Compose file and returns the services whose images changed.
func (s *Service) ApplyImageChanges(ctx context.Context, projectPath string, effective *types.Project, changes map[string]updatertypes.ServiceImageChange) ([]string, error) {
	if len(effective.ComposeFiles) != 1 {
		return nil, errors.New("tag updates require one authoritative Compose file; multi-file selections and overrides must be updated manually")
	}
	logical, err := (acfs.Root{Path: projectPath}).LogicalPath(effective.ComposeFiles[0])
	if err != nil {
		return nil, fmt.Errorf("tag update Compose file must be inside the project directory: %w", err)
	}
	original, err := (acfs.Root{Path: projectPath}).ReadFile(ctx, logical)
	if err != nil {
		return nil, fmt.Errorf("read Compose source for tag update: %w", err)
	}
	updated, services, err := PrepareProjectServiceImages(original, effective, changes)
	if err != nil {
		return nil, err
	}
	if persistErr := PersistProjectServiceImages(ctx, projectPath, logical, original, updated); persistErr != nil {
		return nil, persistErr
	}
	return services, nil
}
