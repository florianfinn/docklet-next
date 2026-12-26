// Source: docklet-next/issues/81
// Revision: 6310cbbb69b086b7dd8e68a2d3431e01b89afbb2
// Retrieved: 2026-10-17
// License: Apache-2.0
// Deviations: Original compatibility boundary; optional-module foundation (#472). M36 #568: historical v20 fingerprint. M63: historical v33 fingerprint. M64: historical v34 fingerprint. M66: historical v35 fingerprint.

package contract

// AgentHubV18Fingerprint preserves the supported pre-module contract boundary.
const AgentHubV18Fingerprint = "425ca5dd725baecb39fc5d66bebde3eb260296f9344255eb4dc79c9fd0fac182"

// AgentHubV19Fingerprint preserves baseline compatibility without new module requests.
const AgentHubV19Fingerprint = "cd658728da4e2de1b4d1c625544b9ef2e48bad0bfba685f7d11cc1651e4d5414"

// AgentHubV20Fingerprint preserves the 1.3.0 agent surface; v21 only adds the deploy.point-no-baseline reason.
const AgentHubV20Fingerprint = "51489456b62b53b9128a6c61a7d5285c341631dcc5fbedb44c87da8d5e8f54fd"

// AgentHubV21Fingerprint is the 1.4.0 surface; v22 only adds hub reads. A v21 agent lacks the candidate run read: Direct
// answers an uncoded 404 and Edge refuses the command (the hub reports a tunnel failure); the web shows the run without counts.
const AgentHubV21Fingerprint = "081a36566f1e1c401e071059756a35b8843e74d52c980a5172e455405f3f793d"

// AgentHubV22Fingerprint is the 1.5.0 surface. v23 adds hub-only proxy adoption, the binding detail and the eligibility read:
// a v22 agent sends no binding detail and has no eligibility read, so the web shows today's generic refusal text.
const AgentHubV22Fingerprint = "c2b15889bef9d47a22c686d268c49119e581536584c9fd0b20bff61d304e1ee4"

// AgentHubV23Fingerprint is the 1.6.0/1.7.0 surface. v24 adds hub-side check plans, target names and the
// missing-local-image reason; a v23 agent reports no plan, so its local job runs show no counts.
const AgentHubV23Fingerprint = "7f484ee06162f4c9fa320d0d7f22c5be1931c8aa1654970b7c19d0ede5b4a12b"

// AgentHubV24Fingerprint is the 1.8.0/1.9.0 surface. v25 adds the proxy metadata-loss acknowledgement: the hub never
// sends it to a v24 agent (update-required instead), which still refuses such targets with unsupported-metadata.
const AgentHubV24Fingerprint = "549960ad70ae87d655e8f2531ee1e6b727e21fb7e7b3f97f6ec835bbeb09c1ca"

const AgentHubV25Fingerprint = "3e0217be385b6cfe40199727ef6f5fbe61c8cd4df588254363fd86f39c2f8ab1"

// AgentHubV26Fingerprint preserves the released surface before the additive attribution refusal.
const AgentHubV26Fingerprint = "1d239d41206123e793e80366c78f926a345313113ed533abd53d19eb1834f7d4"

// AgentHubV27Fingerprint preserves the released surface before the additive binding path (#735).
const AgentHubV27Fingerprint = "11cd114b5d8d0a051899b146b6bdf0df85aee3e7653e42539ae069071803d814"

// AgentHubV28Fingerprint preserves the released surface before the additive rebuild advice (#736).
const AgentHubV28Fingerprint = "390ba313cbc107813a4e3da66f4c156586d2104514d2ddf20798de1c39159112"

// AgentHubV29Fingerprint preserves the surface before health-wait control.
const AgentHubV29Fingerprint = "f692f04c2145211b520f46237539b8b6216de6c7cf2eae715be676924d5b3bcf"

// AgentHubV30Fingerprint preserves the surface before image drift acceptance and the build deploy policy (#816, #817).
const AgentHubV30Fingerprint = "d4df566212ccff376bd0d89ef76d41388178169a5cafd8fe7b636cc1e89c3012"

// AgentHubV31Fingerprint preserves the surface before variable binding metadata (#840, #844).
const AgentHubV31Fingerprint = "53ef36834e28629196b22e3a3dd9c6436d8415bf5aeec367c0e10f0b53d74ac0"

// AgentHubV32Fingerprint preserves the surface before the definition image build hint (#855).
const AgentHubV32Fingerprint = "13adcf541cbca7ec545716dbc693fb565dddcff20aa1560ac510fc4798c88721"

// AgentHubV33Fingerprint preserves the 1.19.x/1.20.0 surface before preparation progress, the self-update layout
// code and the minimum-age causes (M63). A v33 agent gets no preparation key; the hub reports progress as unavailable.
const AgentHubV33Fingerprint = "dd88008d6d347efd0c044ec1be6c9fc37fb31b0b37df8339f6c7e33fefff0461"

// AgentHubV35Fingerprint preserves the 1.22.0 to 1.24.1 surface; v36 only adds refusal and result codes.
const AgentHubV35Fingerprint = "b16f7f198248c6155944e27e3329f2c561284440065c9a1b0fb49cd2ce30b633"

// AgentHubV34Fingerprint preserves the 1.21.0 surface before the M64 confirmations. The hub never sends a v34 agent a
// confirmation field it would reject; such hosts keep today's non-confirmable refusals.
const AgentHubV34Fingerprint = "57e69fc61b868acfcd09e0aa0577330c69dd1cfb2e091076f2fe0418cdb9090b"

// AgentCompatible rejects older contracts and a changed schema at the same version.
func AgentCompatible(version int, fingerprint string) bool {
	if version == 35 {
		return fingerprint == AgentHubV35Fingerprint
	}
	if version == 34 {
		return fingerprint == AgentHubV34Fingerprint
	}
	if version == 33 {
		return fingerprint == AgentHubV33Fingerprint
	}
	if version == 32 {
		return fingerprint == AgentHubV32Fingerprint
	}
	if version == 31 {
		return fingerprint == AgentHubV31Fingerprint
	}
	if version == 30 {
		return fingerprint == AgentHubV30Fingerprint
	}
	if version == 29 {
		return fingerprint == AgentHubV29Fingerprint
	}
	if version == 28 {
		return fingerprint == AgentHubV28Fingerprint
	}
	if version == 27 {
		return fingerprint == AgentHubV27Fingerprint
	}
	if version == 26 {
		return fingerprint == AgentHubV26Fingerprint
	}
	if version == 25 {
		return fingerprint == AgentHubV25Fingerprint
	}
	if version == 24 {
		return fingerprint == AgentHubV24Fingerprint
	}
	if version == 23 {
		return fingerprint == AgentHubV23Fingerprint
	}
	if version == 22 {
		return fingerprint == AgentHubV22Fingerprint
	}
	if version == 21 {
		return fingerprint == AgentHubV21Fingerprint
	}
	if version == 20 {
		return fingerprint == AgentHubV20Fingerprint
	}
	if version == 19 {
		return fingerprint == AgentHubV19Fingerprint
	}
	if version == 18 {
		return version >= MinimumAgentVersion && fingerprint == AgentHubV18Fingerprint
	}
	return version >= MinimumAgentVersion && (version != AgentHubVersion || fingerprint == AgentHubFingerprint)
}

// AgentRecoveryRoute is the complete pre-compatibility forwarding surface.
func AgentRecoveryRoute(method, path string) bool {
	if method == "HEAD" && (path == "/api/health" || path == "/api/environments/0/system/health") {
		return true
	}
	if method == "GET" {
		switch path {
		case "/api/health", "/api/app-version", "/api/version", "/api/environments/0/system/upgrade/check":
			return true
		}
	}
	return method == "POST" && path == "/api/environments/0/system/upgrade"
}

// ModuleCompatible is stricter than the baseline v18 host surface.
func ModuleCompatible(version int, fingerprint string) bool {
	// Proxy module requests changed in contract 20 (M28: resolvers, certificate check,
	// operation kind), so v19 agents get update-required for every module request.
	return (version == 20 && fingerprint == AgentHubV20Fingerprint) || (version == 21 && fingerprint == AgentHubV21Fingerprint) || (version == 22 && fingerprint == AgentHubV22Fingerprint) || (version == 23 && fingerprint == AgentHubV23Fingerprint) || (version == 24 && fingerprint == AgentHubV24Fingerprint) || (version == 25 && fingerprint == AgentHubV25Fingerprint) || (version == 26 && fingerprint == AgentHubV26Fingerprint) || (version == 27 && fingerprint == AgentHubV27Fingerprint) || (version == 28 && fingerprint == AgentHubV28Fingerprint) || (version == 29 && fingerprint == AgentHubV29Fingerprint) || (version == 30 && fingerprint == AgentHubV30Fingerprint) || (version == 31 && fingerprint == AgentHubV31Fingerprint) || (version == 32 && fingerprint == AgentHubV32Fingerprint) || (version == 33 && fingerprint == AgentHubV33Fingerprint) || (version == 34 && fingerprint == AgentHubV34Fingerprint) || (version == 35 && fingerprint == AgentHubV35Fingerprint) || (version >= 36 && fingerprint == AgentHubFingerprint)
}
