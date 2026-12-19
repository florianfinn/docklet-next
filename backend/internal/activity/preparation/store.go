// Source: docklet-next/docs/design/update-deploy-clarity.md
// Revision: 1b32f5072c6b14dbc1ab2c53b96cd1a93d3b5e17
// Retrieved: 2026-12-18
// License: Apache-2.0
// Deviations: Original M63 #871 in-memory preparation progress of a pending stack update.

// Package preparation keeps the advisory per-service check states of update
// preflights while their start request is pending. Records are process-local.
package preparation

import (
	"context"
	"sync"
	"time"

	dto "github.com/florianfinn/docklet-next/types/updater"
)

const (
	// MaxRecords bounds the records of one process; the oldest is evicted first.
	MaxRecords = 64
	// Grace keeps a finished record readable for the dialog's last reads.
	Grace = 2 * time.Minute
	// ActiveLimit caps a record whose admission context carries no deadline.
	ActiveLimit = 5 * time.Minute
)

// Binding is the identity a reader must present: environment, project and actor
// on the hub; registration and target on an agent. Empty fields must match too.
type Binding struct {
	Environment, Project, Actor string
	ManagerID, RegistrationID   string
	ExecutorGeneration, Target  string
}

// Reporter receives the explicit per-service events of one preflight.
type Reporter interface {
	// Seed lists the selected services as waiting; later events name only these rows.
	Seed(services []string)
	// Report moves a seeded row to a preparation state; other names are ignored.
	Report(service, state string)
}

type record struct {
	binding Binding
	forward *Binding
	rows    []dto.PreparationService
	index   map[string]int
	expires time.Time
	seq     uint64
}

// Store holds the records of one process.
type Store struct {
	mu      sync.Mutex
	now     func() time.Time
	records map[string]*record
	seq     uint64
}

func NewStore(now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{now: now, records: map[string]*record{}}
}

// Absent is the one shape for unknown, expired, evicted and foreign keys.
func Absent() dto.UpdatePreparation {
	return dto.UpdatePreparation{Available: false, Services: []dto.PreparationService{}}
}

// Handle is the writer side of one registered record.
type Handle struct {
	store *Store
	rec   *record
	stop  func() bool
}

// Begin registers a record for a fresh preflight. It lives while ctx lives (at
// most ActiveLimit) plus Grace after Finish. A hub record of a remote preflight
// carries the executor identity its reads are forwarded with. A key held by
// another binding is left untouched and the preflight runs without a record.
func (s *Store) Begin(ctx context.Context, key string, binding Binding, forward *Binding) *Handle {
	if s == nil || key == "" {
		return nil
	}
	now := s.now()
	until := now.Add(ActiveLimit)
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(until) {
		until = deadline
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	if existing := s.records[key]; existing != nil && existing.binding != binding {
		return nil
	}
	s.seq++
	if forward != nil {
		copied := *forward
		forward = &copied
	}
	rec := &record{binding: binding, forward: forward, rows: []dto.PreparationService{}, index: map[string]int{}, expires: until.Add(Grace), seq: s.seq}
	s.records[key] = rec
	for len(s.records) > MaxRecords {
		s.evictOldestLocked()
	}
	h := &Handle{store: s, rec: rec}
	h.stop = context.AfterFunc(ctx, h.end)
	return h
}

// Finish ends the active phase; the record stays readable for Grace.
func (h *Handle) Finish() {
	if h == nil {
		return
	}
	h.stop()
	h.end()
}

func (h *Handle) end() {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	if until := h.store.now().Add(Grace); until.Before(h.rec.expires) {
		h.rec.expires = until
	}
}

func (h *Handle) Seed(services []string) {
	if h == nil {
		return
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	rows := make([]dto.PreparationService, 0, min(len(services), dto.PreparationMaxServices))
	index := map[string]int{}
	for _, name := range services {
		if len(rows) == dto.PreparationMaxServices {
			break
		}
		if _, dup := index[name]; dup || name == "" {
			continue
		}
		index[name] = len(rows)
		rows = append(rows, dto.PreparationService{Name: name, State: dto.PreparationWaiting})
	}
	h.rec.rows, h.rec.index = rows, index
}

func (h *Handle) Report(service, state string) {
	if h == nil || !ValidState(state) {
		return
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	if i, ok := h.rec.index[service]; ok {
		h.rec.rows[i].State = state
	}
}

// Get returns a copy of the record when key and binding match, and the executor
// identity a remote record is read from.
func (s *Store) Get(key string, binding Binding) (dto.UpdatePreparation, *Binding) {
	if s == nil {
		return Absent(), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	rec := s.records[key]
	if rec == nil || rec.binding != binding {
		return Absent(), nil
	}
	if rec.forward != nil {
		forward := *rec.forward
		return Absent(), &forward
	}
	return dto.UpdatePreparation{Available: true, Services: append([]dto.PreparationService{}, rec.rows...)}, nil
}

// ValidState reports whether state belongs to the preparation vocabulary.
func ValidState(state string) bool {
	switch state {
	case dto.PreparationWaiting, dto.PreparationChecking, dto.PreparationUpdate, dto.PreparationCurrent, dto.PreparationFailed:
		return true
	}
	return false
}

func (s *Store) pruneLocked(now time.Time) {
	for key, rec := range s.records {
		if !now.Before(rec.expires) {
			delete(s.records, key)
		}
	}
}

func (s *Store) evictOldestLocked() {
	oldest := ""
	var seq uint64
	for key, rec := range s.records {
		if oldest == "" || rec.seq < seq {
			oldest, seq = key, rec.seq
		}
	}
	delete(s.records, oldest)
}

type reporterKey struct{}
type attemptKey struct{}

// WithReporter carries the preflight's reporter to the checker and preflight.
func WithReporter(ctx context.Context, r Reporter) context.Context {
	if r == nil {
		return ctx
	}
	return context.WithValue(ctx, reporterKey{}, r)
}

// FromContext returns the preflight's reporter or a no-op.
func FromContext(ctx context.Context) Reporter {
	if r, ok := ctx.Value(reporterKey{}).(Reporter); ok && r != nil {
		return r
	}
	return noop{}
}

// WithKey carries the key a remote preflight forwards to the executor.
func WithKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, attemptKey{}, key)
}

// KeyFromContext returns the key of a remote preflight with a hub record.
func KeyFromContext(ctx context.Context) string {
	key, _ := ctx.Value(attemptKey{}).(string)
	return key
}

type noop struct{}

func (noop) Seed([]string)         {}
func (noop) Report(string, string) {}
