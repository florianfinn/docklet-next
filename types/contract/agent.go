// Source: docklet-next/docs/design/adapter-live-capabilities.md
// Revision: dfdfa084478d327818d8c57b0973d638f80861f6
// Retrieved: 2026-10-15
// License: Apache-2.0
// Deviations: Original implementation for issue 38; network contract v6 boundary for #203; M16 bind mounts and backup completion; M17 runtime history and personal preferences; M19 backend contracts and target identity integration; unreleased v17 Compose self-update recovery contract. M21 #437: advisory detail. M23 #435: active image summaries. M24 recovery evidence, validation and reason contracts. M26 volume collection routes and target identity code; optional-module foundation (#472). M36 #568 no-baseline deploy point reason (v21). M37 #586 tailnet setup test and candidate run read (v22). M38: proxy adoption, binding detail, update eligibility, onboarding IDs (v23). M41 #626: check plans, target names and the missing-local-image reason (v24). M44 #663: proxy metadata-loss acknowledgement (v25). #735: outside-project binding path (v28). #736: rebuild advice on image update results (v29). Compact full vulnerability list option (v30).
package contract

const AgentHubVersion = 30
const MinimumAgentVersion = 18
const AgentHubFingerprint = "7157869a99b70831de02431f7da4a0c73f6f739ade2fdcb7b070734be7eae81e"
