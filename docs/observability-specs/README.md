# SOBS basic observability — requirements and specs

Scope: the *basic* observability surface — **APM / traces, Log Management, Metrics**
(plus the monitors that sit directly on top of them) — stated as what SOBS must provide, compared to what
it ships today. Out of scope: security products, synthetics, CI visibility, cloud cost, network
monitoring, and anything that only makes sense for multi-tenant SaaS.

Written 2026-11-29. What SOBS must provide is in `01_REQUIREMENTS.md`. SOBS facts come from
this repo (file:line cited inline) — if a claim has no citation, treat it as unverified.

## Documents

| File | What it is | Status |
|------|------------|--------|
| [01_REQUIREMENTS.md](01_REQUIREMENTS.md) | What SOBS must provide (APM, logs, metrics, monitors), `[must]` vs `[optional]` | draft |
| [02_SOBS_CURRENT_STATE.md](02_SOBS_CURRENT_STATE.md) | What SOBS does today for logs/traces/metrics, with code evidence + change constraints | draft |
| [03_GAP_MATRIX.md](03_GAP_MATRIX.md) | Feature-by-feature comparison, priority, effort, golden-corpus impact, ordered spec backlog (§7) | draft |
| [04_IMPLEMENTATION_ROADMAP.md](04_IMPLEMENTATION_ROADMAP.md) | **Authoritative PR order**: dependency waves (hard vs. degraded vs. create-or-reuse edges), shared-file ownership, the four serialized golden re-captures, coverage per wave, gap rows deliberately left unspecced, per-PR implementation status (§2) | done |
| [05_UI_LOOK_AND_FEEL.md](05_UI_LOOK_AND_FEEL.md) | How the UI looks and behaves vs. the required patterns (21 rows), each row assigned to spec 11, 12 or 13. Read from templates, not a running UI | reviewed 2026-11-29 |
| `specs/` | One implementation spec per prioritized gap (backlog order: [03 §7](03_GAP_MATRIX.md)) | **00–10 written, backlog complete**: all five P0 items, 05 trace explorer (also defines the shared `key:value` compiler), 06 log explorer, 07 service map, 08 trace view flame graph / span info, 09 log pipelines / exclusion filters / log-based metrics, 10 service tagging (env scoping) / deployment tracking. Implement in [04 roadmap](04_IMPLEMENTATION_ROADMAP.md) order. The links from captured pages are batched into one re-capture PR (spec 03 §9, roadmap R3). **11–13 are the UI track** from `05_UI_LOOK_AND_FEEL.md`: 11 UI kit + explorer layout (no re-capture), 12 shell/theme/legacy pages (re-capture R4), 13 dashboard layout and variables |
| `prompts/` | Copy-paste agent prompts, same basename as the spec | 00–13 written; the R3 batch is the PR 2 block of prompt 03 |

## How to read the priority

- **P0** — a user would call SOBS broken/incomplete without it, and it's cheap given the
  existing chDB schema.
- **P1** — expected for daily APM/logs/metrics use; moderate effort.
- **P2** — nice to have / `[optional]` in the requirements; only if cheap.
- **Won't do** — conflicts with SOBS goals (single container, single user, ~1 GB RAM).
