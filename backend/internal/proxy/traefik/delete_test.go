// Source: docklet-next/issues/684
// Revision: d71afeba58b68b75efd4cb33c82c9007a616a507
// Retrieved: 2026-11-29
// License: Apache-2.0
// Deviations: Original verified-current Traefik route deletion.

package traefik

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/proxy"
	"github.com/florianfinn/docklet-next/backend/internal/proxy/hostio"
	dto "github.com/florianfinn/docklet-next/types/proxy"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func (x *seam) verifyFile() {
	x.t.Helper()
	b := proxy.Snapshot([]byte(x.read("dynamic/routes.yml")), true)
	require.NoError(x.t, x.db.Exec("INSERT INTO proxy_verified_files(source,path,hash,content) VALUES(?,?,?,?)", "host\x00"+x.i.Source.Canonical, "dynamic/routes.yml", b.Hash, b.Content).Error)
}

func deleteAgent(t *testing.T, x *seam, runtime proxy.Runtime) (*proxy.Agent, dto.ApplyRequest) {
	t.Helper()
	x.now = time.Now()
	a, err := proxy.NewAgent(x.db.DB, runtime, x.d.Engines)
	require.NoError(t, err)
	r := x.request("delete-route")
	r.Generation, r.Instance.Generation, r.Instance.Registration = a.Generation(), a.Generation(), r.Registration
	x.probeFunc = func(args []string) hostio.ExecResult {
		if strings.Contains(strings.Join(args, " "), "docklet-check.invalid") {
			files, _ := filepath.Glob(filepath.Join(x.root, "dynamic", "docklet-check-*.yml"))
			if len(files) > 0 {
				return response(502, "closed")
			}
			return response(404, "")
		}
		if _, err := os.Stat(filepath.Join(x.root, r.Target)); os.IsNotExist(err) {
			return response(404, "")
		}
		return response(200, "old")
	}
	return a, r
}

func TestVerifiedLastRouterDeleteThroughAgent(t *testing.T) {
	x := fixture(t)
	x.verifyFile()
	a, r := deleteAgent(t, x, x.d)
	op, err := a.Apply(t.Context(), r)
	require.NoError(t, err)
	require.Equal(t, dto.Verified, op.State, "%+v", op)
	require.False(t, op.New.Present)
	_, err = os.Stat(filepath.Join(x.root, r.Target))
	require.True(t, os.IsNotExist(err))
	var count int64
	require.NoError(t, x.db.Table("proxy_verified_files").Count(&count).Error)
	require.Zero(t, count)
}

func TestDeleteRequiresCurrentVerifiedSnapshot(t *testing.T) {
	for _, mode := range []string{"verified", "foreign", "stale", "empty", "hash-mismatch", "missing", "read-failure", "named", "at-file"} {
		t.Run(mode, func(t *testing.T) {
			x := fixture(t)
			if mode == "named" {
				x.put("dynamic/routes.yml", strings.Replace(tiny, "service: app", "service: dedicated", 1))
				x.put("dynamic/routes.yml", strings.Replace(x.read("dynamic/routes.yml"), "    app:\n      loadBalancer", "    dedicated:\n      loadBalancer", 1))
			}
			if mode == "at-file" {
				x.put("dynamic/routes.yml", strings.Replace(tiny, "service: app", "service: app@file", 1))
			}
			if mode != "foreign" {
				x.verifyFile()
			}
			r := x.request("delete-route")
			switch mode {
			case "stale":
				x.put("dynamic/routes.yml", tiny+"# operator edit\n")
			case "empty":
				require.NoError(t, x.db.Exec("UPDATE proxy_verified_files SET hash='' ").Error)
			case "hash-mismatch":
				require.NoError(t, x.db.Exec("UPDATE proxy_verified_files SET hash=?", strings.Repeat("a", 64)).Error)
			case "missing":
				require.NoError(t, x.db.Exec("DELETE FROM proxy_verified_files").Error)
			case "read-failure":
				require.NoError(t, x.db.Callback().Query().Before("gorm:query").Register("example:verified-read-failure", func(tx *gorm.DB) {
					if tx.Statement.Table == "proxy_verified_files" {
						_ = tx.AddError(errors.New("store unavailable"))
					}
				}))
			}
			if mode == "stale" {
				r = x.request("delete-route")
			}
			in := x.prepare(r)
			if mode == "verified" || mode == "named" || mode == "at-file" {
				require.False(t, in.New.Present)
			} else {
				require.True(t, in.New.Present)
				require.Contains(t, string(in.New.Content), "services:")
				require.NotContains(t, string(in.New.Content), "routers:")
			}
		})
	}
}

func TestDeleteRetainsSharedServiceAndOtherContent(t *testing.T) {
	for _, extra := range []string{"shared", "middleware", "tls", "tcp", "udp"} {
		t.Run(extra, func(t *testing.T) {
			x := fixture(t)
			content := tiny
			switch extra {
			case "shared":
				content = strings.Replace(tiny, "  routers:\n", "  routers:\n    other:\n      rule: Host(`other.example.com`)\n      service: app@file\n", 1)
			case "middleware":
				content += "  middlewares:\n    headers:\n      headers: {}\n"
			case "tls":
				content += "tls:\n  options:\n    safe:\n      minVersion: VersionTLS12\n"
			case "tcp", "udp":
				content += extra + ": {}\n"
			}
			x.put("dynamic/routes.yml", content)
			x.verifyFile()
			if extra == "tcp" || extra == "udp" {
				_, err := x.attempt(x.request("delete-route"))
				requireCode(t, err, dto.UnsupportedFormat)
				require.Equal(t, content, x.read("dynamic/routes.yml"))
				return
			}
			in := x.prepare(x.request("delete-route"))
			require.True(t, in.New.Present)
			if extra == "shared" {
				require.Contains(t, string(in.New.Content), "services:")
			} else {
				require.NotContains(t, string(in.New.Content), "services:")
			}
		})
	}
}

func TestDeleteCrossFileRefusalAndConcurrentEdit(t *testing.T) {
	x := fixture(t)
	x.verifyFile()
	x.put("dynamic/other.yml", "http: {routers: {other: {rule: 'Host(`other.example.com`)', service: app@file}}}\n")
	_, err := x.attempt(x.request("delete-route"))
	requireCode(t, err, dto.UnsupportedFormat)
	require.Equal(t, tiny, x.read("dynamic/routes.yml"))
	files, err := filepath.Glob(filepath.Join(x.root, "dynamic", ".docklet-*"))
	require.NoError(t, err)
	require.Empty(t, files)
	require.NoError(t, os.Remove(filepath.Join(x.root, "dynamic", "other.yml")))
	in := x.prepare(x.request("delete-route"))
	require.NoError(t, x.d.Stage(t.Context(), in))
	require.NoError(t, x.validate(in))
	x.put(in.Request.Target, tiny+"# concurrent edit\n")
	requireCode(t, x.d.Publish(t.Context(), in), dto.StaleHash)
	require.Equal(t, tiny+"# concurrent edit\n", x.read(in.Request.Target))
}

// These runtime boundaries persist the actual engine intent and Docker effects,
// then emulate losing the process before its next journal transition.
type interruptedDelete struct {
	proxy.Runtime
	boundary string
}

func (r interruptedDelete) Stage(ctx context.Context, in proxy.Intent) error {
	if err := r.Runtime.Stage(ctx, in); err != nil {
		return err
	}
	if r.boundary == "staged" {
		return context.DeadlineExceeded
	}
	return nil
}
func (r interruptedDelete) Publish(ctx context.Context, in proxy.Intent) error {
	if err := r.Runtime.Publish(ctx, in); err != nil {
		return err
	}
	if r.boundary == "published" {
		return context.DeadlineExceeded
	}
	return nil
}

func TestDeleteRestartAtRuntimeBoundaries(t *testing.T) {
	for _, boundary := range []string{"staged", "published", "published-reject", "verified"} {
		t.Run(boundary, func(t *testing.T) {
			x := fixture(t)
			x.verifyFile()
			runtimeBoundary := strings.TrimSuffix(boundary, "-reject")
			a, r := deleteAgent(t, x, interruptedDelete{x.d, runtimeBoundary})
			original, statErr := os.Stat(filepath.Join(x.root, r.Target))
			require.NoError(t, statErr)
			op, err := a.Apply(t.Context(), r)
			if boundary == "verified" {
				require.NoError(t, err)
				require.Equal(t, dto.Verified, op.State)
			} else {
				require.Error(t, err)
			}
			var count int64
			require.NoError(t, x.db.Table("proxy_verified_files").Count(&count).Error)
			if boundary == "verified" {
				require.Zero(t, count)
			} else {
				require.EqualValues(t, 1, count, "a pending delete retains verified ownership")
			}
			engines := x.d.Engines
			if boundary == "published-reject" {
				engines = proxy.Engines{dto.Traefik: rejectDelete{x.e}}
			}
			a, err = proxy.NewAgent(x.db.DB, x.d, engines)
			require.NoError(t, err)

			op, err = a.Query(t.Context(), dto.Query{ID: r.ID, Instance: r.Instance, Generation: r.Generation, Registration: r.Registration})
			require.NoError(t, err)
			if boundary == "verified" || boundary == "published" {
				require.Equal(t, dto.Verified, op.State)
				return
			}
			if boundary == "staged" {
				require.Equal(t, dto.Rejected, op.State)
			} else {
				require.Equal(t, dto.Restored, op.State)
			}
			require.Equal(t, tiny, x.read(r.Target))
			restored, statErr := os.Stat(filepath.Join(x.root, r.Target))
			require.NoError(t, statErr)
			require.True(t, os.SameFile(original, restored), "rollback keeps the original inode")
		})
	}
}

type rejectDelete struct{ proxy.Engine }

func (e rejectDelete) Observe(context.Context, proxy.Intent, bool) (proxy.Observation, error) {
	return proxy.Observation{Restore: true, Reason: dto.ProxyRejected}, nil
}

func TestDeleteOwnershipReadFailureThroughAgent(t *testing.T) {
	x := fixture(t)
	x.verifyFile()
	a, r := deleteAgent(t, x, x.d)
	require.NoError(t, x.db.Callback().Query().Before("gorm:query").Register("example:ownership-unavailable", func(tx *gorm.DB) {
		if tx.Statement.Table == "proxy_verified_files" {
			_ = tx.AddError(errors.New("ownership store unavailable"))
		}
	}))
	op, err := a.Apply(t.Context(), r)
	require.NoError(t, err)
	require.Equal(t, dto.Verified, op.State)
	require.True(t, op.New.Present)
	require.Contains(t, x.read(r.Target), "services:")
	require.NotContains(t, x.read(r.Target), "routers:")
}

func TestDeleteOpaqueProviderErrorRefusesZeroWrites(t *testing.T) {
	x := fixture(t)
	x.verifyFile()
	x.put("dynamic/auth.secret.yml", "opaque")
	x.logs = epoch.Add(time.Minute).Format(time.RFC3339Nano) + ` ERR error="current" providerName=file` + "\n"
	_, err := x.attempt(x.request("delete-route"))
	requireCode(t, err, dto.ProxyRejected)
	require.Equal(t, tiny, x.read("dynamic/routes.yml"))
	files, err := filepath.Glob(filepath.Join(x.root, "dynamic", ".docklet-*"))
	require.NoError(t, err)
	require.Empty(t, files)
}

// Inject the failure at the ownership lookup, after the graph copy has succeeded.
type ownershipBoundary struct {
	runtime
	before func()
}

func (r ownershipBoundary) LastVerified(ctx context.Context, i dto.Instance, p string) (proxy.Bytes, bool, error) {
	r.before()
	return r.runtime.LastVerified(ctx, i, p)
}

func TestDeleteOwnershipLookupPreservesRuntimeFailures(t *testing.T) {
	for _, mode := range []string{"identity", "docker-read"} {
		t.Run(mode, func(t *testing.T) {
			x := fixture(t)
			x.verifyFile()
			r := x.request("delete-route")
			x.e.run = ownershipBoundary{x.d, func() {
				x.mu.Lock()
				defer x.mu.Unlock()
				if mode == "identity" {
					x.inspect.ID = "replacement-container"
				} else {
					x.inspectFailures = 1
				}
			}}
			_, err := x.attempt(r)
			require.Error(t, err)
			var store *proxy.VerifiedFileReadError
			require.False(t, errors.As(err, &store), "runtime failures cannot become optional ownership evidence")
			if mode == "identity" {
				requireCode(t, err, dto.ContainerChanged)
			}
			require.Equal(t, tiny, x.read(r.Target))
		})
	}
}

// Removing the dedicated service must not take a sibling router whose service
// lives in another file: only mappings the removal leaves empty go (S3-1).
func TestDeleteKeepsSiblingRouterAndFile(t *testing.T) {
	x := fixture(t)
	content := strings.Replace(tiny, "  routers:\n", "  routers:\n    other:\n      rule: Host(`other.example.com`)\n      service: svc2\n", 1)
	x.put("dynamic/routes.yml", content)
	x.put("dynamic/b.yml", "http:\n  services:\n    svc2:\n      loadBalancer:\n        servers: [{url: 'http://192.0.2.2:8080'}]\n")
	x.verifyFile()
	in, err := x.attempt(x.request("delete-route"))
	require.NoError(t, err)
	require.True(t, in.New.Present, "the file still holds another router")
	require.Contains(t, string(in.New.Content), "other:")
	require.Contains(t, string(in.New.Content), "service: svc2")
	require.NotContains(t, string(in.New.Content), "192.0.2.1", "the dedicated service goes")
}

// A service another service or middleware names (weighted, mirroring,
// failover, errors), in this or another file, stays with the file (S3-2).
func TestDeleteKeepsServiceNamedByOtherDefinitions(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"weighted":       {"dynamic/routes.yml": tiny + "    wrr:\n      weighted:\n        services:\n          - name: app\n"},
		"mirroring":      {"dynamic/routes.yml": tiny + "    mir:\n      mirroring:\n        service: app\n"},
		"failover":       {"dynamic/routes.yml": tiny + "    fo:\n      failover:\n        service: app\n        fallback: app\n"},
		"errors":         {"dynamic/routes.yml": tiny + "  middlewares:\n    err:\n      errors:\n        status: ['500']\n        service: app\n        query: /\n"},
		"weighted other": {"dynamic/routes.yml": tiny, "dynamic/wrr.yml": "http:\n  services:\n    wrr:\n      weighted:\n        services:\n          - name: app@file\n"},
		"errors other":   {"dynamic/routes.yml": tiny, "dynamic/mw.yml": "http:\n  middlewares:\n    err:\n      errors:\n        status: ['500']\n        service: app@file\n        query: /\n"},
	} {
		t.Run(name, func(t *testing.T) {
			x := fixture(t)
			for path, content := range files {
				x.put(path, content)
			}
			x.verifyFile()
			in, err := x.attempt(x.request("delete-route"))
			if strings.HasPrefix(name, "errors") {
				// The errors middleware is outside the editable subset: refused, nothing written.
				requireCode(t, err, dto.UnsupportedFormat)
				return
			}
			require.NoError(t, err)
			require.True(t, in.New.Present, "a referenced service keeps its file")
			require.Contains(t, string(in.New.Content), "192.0.2.1", "a referenced service stays")
		})
	}
}

// A fallback router can still answer the deleted host (301 to HTTPS), so the
// observer cannot see the route gone and proves the reload with a load marker.
// The marker must not stage over the rollback inode kept at TempPath.
func TestVerifiedLastRouterDeleteBehindFallbackUsesMarker(t *testing.T) {
	for _, after := range []int{301, 200} {
		t.Run(fmt.Sprint(after), func(t *testing.T) {
			x := fixture(t)
			x.verifyFile()
			a, r := deleteAgent(t, x, x.d)
			deleted := x.probeFunc
			x.probeFunc = func(args []string) hostio.ExecResult {
				if !strings.Contains(strings.Join(args, " "), "docklet-check.invalid") {
					if _, err := os.Stat(filepath.Join(x.root, r.Target)); os.IsNotExist(err) {
						return response(after, "fallback")
					}
				}
				return deleted(args)
			}
			op, err := a.Apply(t.Context(), r)
			require.NoError(t, err)
			require.Equal(t, dto.Verified, op.State, "%+v", op)
			_, err = os.Stat(filepath.Join(x.root, r.Target))
			require.True(t, os.IsNotExist(err))
			left, _ := filepath.Glob(filepath.Join(x.root, "dynamic", "*docklet*"))
			require.Empty(t, left, "no transient file survives settlement")
		})
	}
}

// interruptedMark leaves the persisted marking state a crash can leave: the
// marker staged (and optionally published) beside the kept rollback inode.
type interruptedMark struct {
	proxy.Engine
	root      string
	published bool
}

func (e interruptedMark) Mark(_ context.Context, in proxy.Intent) error {
	staged := filepath.Join(e.root, proxy.MarkerStagingPath(in))
	if err := os.WriteFile(staged, []byte("partial"), 0o644); err != nil {
		return err
	}
	if e.published {
		if err := os.Rename(staged, filepath.Join(e.root, in.MarkerPath)); err != nil {
			return err
		}
	}
	return context.DeadlineExceeded
}

// A restart in the marking state of a delete removes the leftover marker
// files, keeps the rollback inode until settlement and then verifies the load.
func TestDeleteRecoversFromInterruptedMarker(t *testing.T) {
	for _, published := range []bool{false, true} {
		t.Run(fmt.Sprint("published=", published), func(t *testing.T) {
			x := fixture(t)
			x.verifyFile()
			original, err := os.Stat(filepath.Join(x.root, "dynamic/routes.yml"))
			require.NoError(t, err)
			a, r := deleteAgent(t, x, x.d)
			deleted := x.probeFunc
			x.probeFunc = func(args []string) hostio.ExecResult {
				if !strings.Contains(strings.Join(args, " "), "docklet-check.invalid") {
					if _, err := os.Stat(filepath.Join(x.root, r.Target)); os.IsNotExist(err) {
						return response(301, "fallback")
					}
				}
				return deleted(args)
			}
			a, err = proxy.NewAgent(x.db.DB, x.d, proxy.Engines{dto.Traefik: interruptedMark{x.e, x.root, published}})
			require.NoError(t, err)
			_, err = a.Apply(t.Context(), r)
			require.Error(t, err)
			saved, err := filepath.Glob(filepath.Join(x.root, "dynamic", ".docklet-"+r.ID+".tmp"))
			require.NoError(t, err)
			require.Len(t, saved, 1, "the rollback inode stays at the temp path")
			kept, err := os.Stat(saved[0])
			require.NoError(t, err)
			require.True(t, os.SameFile(original, kept))

			a, err = proxy.NewAgent(x.db.DB, x.d, x.d.Engines)
			require.NoError(t, err)
			op, err := a.Query(t.Context(), dto.Query{ID: r.ID, Instance: r.Instance, Generation: r.Generation, Registration: r.Registration})
			require.NoError(t, err)
			require.Equal(t, dto.Verified, op.State, "%+v", op)
			_, err = os.Stat(filepath.Join(x.root, r.Target))
			require.True(t, os.IsNotExist(err))
			left, _ := filepath.Glob(filepath.Join(x.root, "dynamic", "*docklet*"))
			require.Empty(t, left, "no transient file survives settlement")
		})
	}
}
