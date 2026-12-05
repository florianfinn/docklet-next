// Source: docklet-next/issues/765
// Revision: 7f2b85eccf3c79af1fa8795a456e7497628c36bb
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original connection-bound runtime control admission.
package remenv

import "context"

type agentAdmissionKey struct{}
type agentAdmission struct {
	endpoint string
	version  int
}

// WithAgentAdmission attaches the verdict for the credential session admitted by AgentAccess.
func WithAgentAdmission(ctx context.Context, endpoint string, version int) context.Context {
	return context.WithValue(ctx, agentAdmissionKey{}, agentAdmission{endpoint, version})
}
func AgentAdmissionAllows(ctx context.Context, endpoint string, minimum int) bool {
	admission, ok := ctx.Value(agentAdmissionKey{}).(agentAdmission)
	return ok && admission.endpoint == endpoint && admission.version >= minimum
}
