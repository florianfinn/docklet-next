// Source: docklet-next/docs/design/adapter-live-capabilities.md
// Revision: dfdfa084478d327818d8c57b0973d638f80861f6
// Retrieved: 2026-10-15
// License: Apache-2.0
// Deviations: Original implementation for issue 38; network contract v6 boundary for #203; M16 bind mounts and backup completion; M17 runtime history and personal preferences; M19 backend contracts and target identity integration; unreleased v17 Compose self-update recovery contract. M21 #437: advisory detail. M23 #435: active image summaries. M24 recovery evidence, validation and reason contracts. M26 volume collection routes and target identity code; optional-module foundation (#472). M36 #568 no-baseline deploy point reason (v21). M37 #586 tailnet setup test and candidate run read (v22). M38: proxy adoption, binding detail, update eligibility, onboarding IDs (v23). M41 #626: check plans, target names and the missing-local-image reason (v24). M44 #663: proxy metadata-loss acknowledgement (v25). #735: outside-project binding path (v28). #736: rebuild advice on image update results (v29). M56 #816/#817: image drift acceptance and the build deploy policy (v31). M60 #840/#844: optional variable binding metadata (v32). #855: definition image build hint on drifted services (v33). M63 #871 #515 #880: preparation progress, self-update layout code, minimum-age causes (v34). M64 #533 #853: confirmable warnings, honest unreadable reasons, env-write label edit (v35). M66: host address redirects and incomplete backups (v36).
package contract

const AgentHubVersion = 36
const MinimumAgentVersion = 18
const AgentHubFingerprint = "f05bfb315b76d4978b9271cce25d66c2e18a24a45544215ca924e247c2386777"
