// Source: docklet-next/issues/473
// Revision: 02c2a7139b3e0b1f3ec2790f403710de35ef051c
// Retrieved: 2026-11-16
// License: Apache-2.0
// Deviations: Original Traefik v3 engine.

package traefik

import (
	"context"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/florianfinn/docklet-next/backend/internal/proxy"
	"github.com/florianfinn/docklet-next/backend/internal/proxy/hostio"
	dto "github.com/florianfinn/docklet-next/types/proxy"
)

func routeProbes(r dto.Route, inv dto.Inventory) []probe {
	calls, err := parseRule(r.Rule)
	if err != nil {
		return []probe{{Route: r.ID, Reason: dto.NotObservable}}
	}
	hosts := []string{}
	hostMatcher := false
	requestPath := "/"
	for _, c := range calls {
		switch c.name {
		case "Host":
			hostMatcher = true
			hosts = append(hosts, c.args[0])
		case "HostRegexp":
			hostMatcher = true
			expression := c.args[0]
			prefix := "^[a-z0-9-]+\\."
			if strings.HasPrefix(expression, prefix) && strings.HasSuffix(expression, "$") {
				hosts = append(hosts, "docklet-probe."+strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(expression, prefix), "$"), "\\.", "."))
			}
		case "Path", "PathPrefix":
			requestPath = c.args[0]
		}
	}
	if len(hosts) == 0 && !hostMatcher {
		hosts = []string{"probe.example.test"}
	}
	out := []probe{}
	for _, ep := range inv.EntryPoints {
		if len(r.EntryPoints) > 0 && !contains(r.EntryPoints, ep.Name) {
			continue
		}
		if strings.HasSuffix(ep.Address, "/udp") {
			continue
		}
		_, port, err := net.SplitHostPort(strings.TrimSuffix(ep.Address, "/tcp"))
		if err != nil {
			continue
		}
		scheme := "http"
		if ep.TLS || r.TLS {
			scheme = "https"
		}
		for _, host := range hosts {
			u := url.URL{Scheme: scheme, Host: net.JoinHostPort("127.0.0.1", port), Path: requestPath}
			out = append(out, probe{Route: r.ID, Host: host, URL: u.String(), EntryPoint: ep.Name})
		}
	}
	if len(out) == 0 {
		return []probe{{Route: r.ID, Reason: dto.NotObservable}}
	}
	return out
}
func markerProbe(id string, inv dto.Inventory) probe {
	for _, ep := range inv.EntryPoints {
		if ep.TLS || strings.HasSuffix(ep.Address, "/udp") {
			continue
		}
		_, port, err := net.SplitHostPort(strings.TrimSuffix(ep.Address, "/tcp"))
		if err == nil {
			return probe{Route: ep.Name, Host: id + ".docklet-check.invalid", URL: "http://127.0.0.1:" + port + "/"}
		}
	}
	return probe{Reason: dto.NotObservable}
}
func (e *engine) probe(ctx context.Context, i dto.Instance, p probe) (hostio.Response, error) {
	if runner, ok := e.run.(interface {
		Probe(context.Context, dto.Instance, string, string) (hostio.Response, error)
	}); ok {
		response, err := runner.Probe(ctx, i, p.Host, p.URL)
		if response.Certificate != nil {
			response.Certificate.Route.Name = p.Route
			if _, name, ok := strings.Cut(p.Route, "#"); ok {
				response.Certificate.Route.Name = name
			}
			response.Certificate.Route.EntryPoint = p.EntryPoint
		}
		return response, err
	}
	res, err := e.run.Exec(ctx, i, "probe", "", p.Host, p.URL)
	return hostio.ParseProbe(res, err)
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// providerError counts aggregate file-provider failures and records naming a
// router, service or middleware in scope; other providers' records (ACME,
// docker) and unrelated routers never reject a change.
func providerError(line string, scope []string) bool {
	plain := ansi.ReplaceAllString(line, "")
	lower := strings.ToLower(plain)
	// Provider parser errors and router-build failures appear at INFO and ERROR;
	// JSON error records may have no message field at all.
	failure := strings.Contains(lower, `"error":`) || strings.Contains(lower, " error=") || strings.Contains(lower, " err ") || strings.Contains(lower, "level=error") || strings.Contains(lower, `"level":"error"`) || strings.HasPrefix(lower, "err ")
	if !failure {
		return false
	}
	if name, ok := logProvider(lower); ok {
		return name == "file"
	}
	if strings.Contains(lower, "file provider") || strings.Contains(lower, "configuration file") {
		return true
	}
	// Traefik names are case-sensitive: app@file and App@file are distinct.
	for _, n := range scope {
		if mentions(plain, n) {
			return true
		}
	}
	return false
}
func logProvider(lower string) (string, bool) {
	for _, key := range []string{`"providername":"`, "providername="} {
		if _, rest, ok := strings.Cut(lower, key); ok {
			end := strings.IndexAny(rest, "\"\\ \t,}")
			if end < 0 {
				end = len(rest)
			}
			return strings.Trim(rest[:end], `"`), true
		}
	}
	return "", false
}

// mentions matches a qualified name only as a whole token, byte for byte.
func mentions(text, name string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], name)
		if i < 0 {
			return false
		}
		i += from
		end := i + len(name)
		if (i == 0 || !nameByte(text[i-1])) && (end == len(text) || !nameByte(text[end])) {
			return true
		}
		from = i + 1
	}
}
func nameByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-' || b == '_' || b == '.' || b == '@'
}
func (e *engine) checkLogs(ctx context.Context, i dto.Instance, since time.Time, scope []string) error {
	if since.IsZero() {
		return dto.Fail(dto.LogsUnavailable, 409)
	}
	return e.run.Logs(ctx, i, since, func(batch string) error {
		for _, line := range strings.Split(batch, "\n") {
			line = strings.TrimPrefix(line, "[STDERR] ")
			text := line
			if head, rest, ok := strings.Cut(line, " "); ok {
				if stamp, err := time.Parse(time.RFC3339Nano, head); err == nil {
					if stamp.Before(since) {
						continue
					}
					text = rest
				}
			}
			if providerError(text, scope) {
				return dto.Fail(dto.ProxyRejected, 422)
			}
		}
		return nil
	})
}

// noRoute is Traefik's no-route answer as BusyBox reports it: wget stops at the
// first 4xx status line, so no headers and no body are available.
func noRoute(r hostio.Response) bool {
	if r.Probe != nil && r.Probe.Client == dto.HelperClient {
		return r.Status == 404 && !r.Followed && !r.Truncated && r.BodyHash == "b16e15764b8bc06c5c3f9f19bc8b99fa48e7894aa5a6ccdad65da49bbf564793"
	}
	return r.Status == 404 && !r.Followed && len(r.Headers) == 0 && r.BodyHash == ""
}
func routingEvidence(kind string, before, after hostio.Response) bool {
	if after.Status == 0 || hostio.GatewayError(after.Status) {
		return false
	}
	switch kind {
	case "create-route":
		return noRoute(before) && !noRoute(after)
	case "delete-route":
		return before.Status != 0 && !noRoute(before) && noRoute(after)
	default:
		return before.Status != 0 && !noRoute(after) && hostio.Differs(before, after)
	}
}
func unverified(code dto.Reason) proxy.Observation {
	return proxy.Observation{State: dto.AppliedUnverified, Reason: code}
}
func deadlineObservation(s engineState, marked bool, lastReason dto.Reason, unanswered bool) proxy.Observation {
	if s.Unresolved && unanswered {
		return proxy.Observation{Restore: true, Reason: dto.ProxyRejected}
	}
	if !marked && s.Marker.Reason == "" {
		return proxy.Observation{NeedsMarker: true}
	}
	if marked && lastReason == dto.NoObservableDifference {
		lastReason = dto.NotObservable
	}
	if s.Marker.Reason != "" && lastReason == dto.NoObservableDifference {
		lastReason = s.Marker.Reason
	}
	return unverified(lastReason)
}
func (e *engine) Observe(ctx context.Context, in proxy.Intent, marked bool) (observation proxy.Observation, observeErr error) {
	ctx = hostio.WithProbeOperation(ctx, in.Request.ID)
	s, err := state(in)
	if err != nil {
		return proxy.Observation{}, err
	}
	if err = proxy.EnsureProbePrepared(ctx, e.run, in.Request.Instance); err != nil {
		return proxy.Observation{}, err
	}
	budget := time.Duration(s.Inventory.ThrottleMillis)*2*time.Millisecond + hostio.HelperProbeBudget
	deadline := e.now().Add(budget)
	parent := ctx
	ctx, cancel := e.limit(ctx, budget)
	defer cancel()
	// Recovery starts a fresh window. Publication still bounds log evidence.
	var certificate *dto.CertificateObservation
	var probeEvidence *dto.ProbeEvidence
	defer func() {
		if observeErr == nil && observation.Reason != dto.ContainerChanged {
			observation.Certificate, observation.Probe = certificate, probeEvidence
		}
	}()
	lastReason := dto.NoObservableDifference
	unanswered := false
	for {
		if ctx.Err() != nil {
			if parent.Err() != nil {
				return proxy.Observation{}, parent.Err()
			}
			return deadlineObservation(s, marked, lastReason, unanswered), nil
		}
		if err = e.checkLogs(ctx, in.Request.Instance, in.PublishedAt, s.Scope); err != nil {
			code := reason(err, dto.LogsUnavailable)
			if code == dto.ProxyRejected {
				return proxy.Observation{Restore: true, Reason: code}, nil
			}
			return unverified(code), nil
		}
		all := len(s.Probes) > 0 && !s.ForceMarker
		unanswered = false
		for _, p := range s.Probes {
			if ctx.Err() != nil {
				all = false
				if s.Unresolved {
					unanswered = true
				}
				break
			}
			if p.Reason != "" {
				all = false
				lastReason = p.Reason
				if s.Unresolved {
					unanswered = true
				}
				continue
			}
			after, probeErr := e.probe(ctx, in.Request.Instance, p)
			if probeErr != nil && hostio.ProbeTransient(probeErr) && ctx.Err() == nil {
				return proxy.Observation{}, probeErr
			}
			if probeErr == nil {
				probeEvidence = after.Probe
				if after.Certificate != nil {
					certificate = after.Certificate
				}
			}
			if probeErr != nil {
				all = false
				lastReason = reason(probeErr, dto.NotObservable)
				if s.Unresolved {
					unanswered = true
				}
				continue
			}
			// Any 404 after the change counts as unanswered for an acknowledged reference.
			if after.Status == 0 || after.Status == 404 {
				unanswered = true
			}
			if !routingEvidence(in.Request.Change.Kind, p.Before, after) {
				all = false
			}
		}
		evidence := dto.EvidenceKind("")
		if all && !marked && ctx.Err() == nil && e.now().Before(deadline) {
			evidence = dto.Routing
		}
		if marked && (!s.Unresolved || !unanswered) {
			if s.Marker.Reason != "" {
				return unverified(s.Marker.Reason), nil
			}
			answer, probeErr := e.probe(ctx, in.Request.Instance, s.Marker)
			if probeErr != nil {
				lastReason = reason(probeErr, dto.NotObservable)
			} else if answer.Status != 0 && answer.Status != 404 && hostio.Differs(s.Marker.Before, answer) && ctx.Err() == nil && e.now().Before(deadline) {
				// A closed upstream can prove marker load, never successful route delivery.
				evidence = dto.Load
			}
		}
		if evidence != "" {
			if err = e.checkLogs(ctx, in.Request.Instance, in.PublishedAt, s.Scope); err != nil {
				if reason(err, "") == dto.ProxyRejected {
					return proxy.Observation{Restore: true, Reason: dto.ProxyRejected}, nil
				}
				return unverified(reason(err, dto.LogsUnavailable)), nil
			}
			if ctx.Err() != nil || !e.now().Before(deadline) {
				return deadlineObservation(s, marked, lastReason, unanswered), nil
			}
			return proxy.Observation{State: dto.Verified, Evidence: evidence}, nil
		}
		if !e.now().Before(deadline) || ctx.Err() != nil {
			if parent.Err() != nil {
				return proxy.Observation{}, parent.Err()
			}
			if lastReason == dto.ExecRunning {
				lastReason = dto.NoObservableDifference
			}
			return deadlineObservation(s, marked, lastReason, unanswered), nil
		}
		if err = e.wait(ctx, 250*time.Millisecond); err != nil {
			if ctx.Err() != nil && parent.Err() == nil {
				return deadlineObservation(s, marked, lastReason, unanswered), nil
			}
			return proxy.Observation{}, err
		}
	}
}
func (e *engine) Mark(ctx context.Context, in proxy.Intent) error {
	s, err := state(in)
	if err != nil {
		return err
	}
	if s.Marker.Reason != "" {
		return dto.Fail(s.Marker.Reason, 409)
	}
	if in.MarkerPath == "" || !namePattern.MatchString(in.Request.ID) {
		return dto.Fail(dto.InvalidInput, 422)
	}
	// Framework owns this exact transient name and its cleanup/recovery lifecycle.
	expected := "docklet-check-" + in.Request.ID + ".yml"
	if !strings.HasSuffix(in.MarkerPath, "/"+expected) && in.MarkerPath != expected {
		return dto.Fail(dto.InvalidInput, 422)
	}
	text, err := render(map[string]any{"http": map[string]any{"routers": map[string]any{"docklet-check-" + in.Request.ID: map[string]any{"rule": "Host(`" + s.Marker.Host + "`)", "entryPoints": []string{s.Marker.Route}, "service": "docklet-check-" + in.Request.ID}}, "services": map[string]any{"docklet-check-" + in.Request.ID: backend([]string{"http://127.0.0.1:1"})}}}, 0)
	if err != nil {
		return err
	}
	text += "\n"
	w, err := e.run.Writer(ctx, in.Request.Instance)
	if err != nil {
		return err
	}
	// Stage under a protocol-owned temporary name; a file provider must never
	// observe a partially written marker.
	staging := proxy.MarkerStagingPath(in)
	if err = w.Write(ctx, staging, []byte(text), 0644); err != nil {
		return err
	}
	return w.Replace(ctx, staging, in.MarkerPath)
}

func (e *engine) CheckCertificate(ctx context.Context, i dto.Instance, q dto.CertificateCheckRequest) (dto.CertificateObservation, error) {
	read, err := e.Read(ctx, i)
	if err != nil {
		return dto.CertificateObservation{}, err
	}
	route, err := proxy.CertificateRoute(read, q)
	if err != nil {
		return dto.CertificateObservation{}, err
	}
	if err = proxy.PrewarmProbe(ctx, e.run, i); err != nil {
		return dto.CertificateObservation{}, err
	}
	for _, p := range routeProbes(route, read.Inventory) {
		if p.Reason != "" || !strings.HasPrefix(p.URL, "https://") || p.Host != q.Host {
			continue
		}
		response, err := e.probe(ctx, i, p)
		if err != nil {
			return dto.CertificateObservation{}, err
		}
		// Re-read after collection so an edited route cannot give a current result.
		after, err := e.Read(ctx, i)
		if err != nil {
			return dto.CertificateObservation{}, err
		}
		if _, err = proxy.CertificateRoute(after, q); err != nil {
			return dto.CertificateObservation{}, err
		}
		entry := ""
		for _, ep := range read.Inventory.EntryPoints {
			_, port, _ := net.SplitHostPort(strings.TrimSuffix(ep.Address, "/tcp"))
			if strings.Contains(p.URL, "127.0.0.1:"+port+"/") {
				entry = ep.Name
				break
			}
		}
		return proxy.CertificateResult(response, route.Name, entry)
	}
	return dto.CertificateObservation{}, dto.Fail(dto.CertificateUnavailable, 409)
}
