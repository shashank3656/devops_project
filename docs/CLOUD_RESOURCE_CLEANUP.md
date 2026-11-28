# CLOUD-RCL-01 — Resource Cleanup Lifecycle

Identify potentially unused resources, verify dependencies and ownership, and track reviewed retirement safely.

> **Current acceptance (supersedes older MVP notes):** Phases 1–3 + C/D are implemented in product. **Live cloud deletion remains gated** (`CLEANUP_EXECUTION_ENABLED` off by default; live mode requires additional flags). Older BRD lines that say Phase 3 is “not delivered,” “execution disabled in MVP forever,” or that the dashboard shows only “approved plans” / “14-day trend” are superseded by this document.

## Phases

| Phase | Scope | Status |
| --- | --- | --- |
| 1 | Read-only discovery + owner Keep / Investigate / Assign / Retire | Implemented |
| 2 | Retirement plan generation, irreversibility ack, preflight | Implemented |
| 3 | Narrow execution adapters, approval separation, savings verification | Implemented (dual kill-switch; live delete off by default) |
| C | Run history filters + Cost soft-link | Implemented |
| D | Optional discovery schedule | Implemented (UI always visible; worker runs only when `CLEANUP_AUTO_SCHEDULE_ENABLED`) |

## Acceptance highlights (post-review)

- **Operational totals always exclude demo fixtures.** Scorecards, charts, and potential savings never include `[FIXTURE]` / demo candidates. **Show sample resources** only shows a separate preview list. Fixtures cannot enter retirement plans or execution.
- **Unconnected projects** get a compact Connect → first scan → review layout. Scorecards and charts appear after onboarded accounts and scan data exist. Incomplete evidence never claims continuous inactivity in the reason text.
- **Evidence completeness** reflects continuous observation coverage. Incomplete windows display **Incomplete evidence**; inventory snapshots alone do not mark attachment/retention as Passed.
- **Dashboard scorecards:** awaiting review, blocked/incomplete evidence, **plans awaiting approval**, **plans with verified savings** (count). Potential money is shown separately as estimated USD/month.
- **Charts:** candidates by type, **30-day review trend** (gaps for unobserved days), **Retirement pipeline** (resource/plan counts).
- **Retirement draft** binds targets and acknowledgements; it is not approval or execution eligibility.
- **Retirement readiness** on each candidate derives owner / evidence / dependencies / approval / execution from the same checks used to authorize execution. Ready ≠ safe to delete.
- **Simulation** records `simulation_completed` only — it never retires inventory or creates verified savings.
- **Viewers** can read Cleanup; mutations require write permission. Separate approver is required by default.
- **Discovery schedule** control is always shown for managers; enabling it still depends on onboarded accounts and the auto-schedule worker flag.

## Navigation

Infrastructure → **Cleanup** (`/cleanup`)

- `/cleanup` — first-use connect CTA when no accounts; otherwise scorecards, charts (when data exists), coverage, recent scans (incl. Queued filter), candidates, onboarded accounts
- `/cleanup/runs/new` — **manual run wizard**: select onboarded cloud accounts → regions → rules → start
- `/cleanup/runs/[id]` — run status, per-account/region coverage, and candidates from that run
- `/cleanup/[id]` — candidate detail tabs (Overview, Dependencies, Activity evidence, Retirement plan, Audit)
- `/cleanup/new` — propose retirement plan when eligible targets exist (safety confirmations, execution window, irreversibility); short-circuits when no accounts or no targets
- `/cleanup/plan/[id]` — approve / cancel / execute (when enabled) / verify savings

Prerequisite: NF-01 **Cloud Accounts** onboarded. No connected account → empty state CTA to `/cloud-accounts`.

## Pilot rules

- Unattached block volumes (evidence window default 14 days, configurable)
- Unassociated static addresses

“Unattached”, “idle”, or “old” is evidence for review, **not** permission to delete. Scan gaps mark evidence incomplete. Owner silence never becomes consent. Quarantine is **not** offered for pilot adapters (no reversible restore path).

## Phase 3 execution

Dual kill-switch:

1. `CLEANUP_EXECUTION_ENABLED=true` — unlocks `/plans/{id}/execute`
2. Default mode is **`simulate`** (records `simulation_completed` drill intent only — does **not** retire inventory or create verified savings). Live cloud deletes require `CLEANUP_EXECUTION_MODE=live` **and** `CLEANUP_LIVE_DELETE=true`.

Flow:

1. Owner proposes retirement with safety confirmations (`iac_unmanaged`, `activity_reviewed`, `irreversible_effect` on retire decisions). Optional `expected_updated_at` rejects stale edits (409).
2. Create immutable plan with irreversibility acknowledgement.
3. Run preflight — unknown/blocked safety deps block approval and execution.
4. **Separate approver** approves (default; disable with `CLEANUP_REQUIRE_SEPARATE_APPROVER=false`).
5. Execute one resource at a time with `confirm_phrase=DELETE` (optional `Idempotency-Key`). CAS claim prevents concurrent runs; partial failure stops the rest; re-execute skips already succeeded / simulated candidates.
6. Provider verification (simulate: drill success without cloud calls; live: EC2 Describe after DeleteVolume / ReleaseAddress).
7. Later **verify-savings** records bill impact separately from deletion — blocked until at least one live provider-verified success exists (simulate-only plans cannot inflate verified savings).

Recovery limits are shown before execute. Deleted volumes depend on prior backups; released addresses may be unrecoverable.

## API

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/api/cleanup` | Scorecards + charts + coverage + accounts + runs + candidates + plans |
| GET | `/api/cleanup/accounts` | Onboarded cloud accounts available for this project |
| POST | `/api/cleanup/runs` | **Manual** scan: `cloud_account_ids`, `regions`, `rules`, evidence window |
| GET | `/api/cleanup/runs` | List runs |
| GET | `/api/cleanup/runs/{id}` | Run detail + account/region coverage + candidates |
| POST | `/api/cleanup/scan` | Legacy unscoped scan (prefer `/runs`) |
| POST | `/api/cleanup/seed-fixtures` | Non-prod sample resources (blocked in production) |
| GET | `/api/cleanup/candidates` | List candidates (`state`, `cleanup_run_id` optional) |
| GET | `/api/cleanup/candidates/{id}` | Detail + dependency checks + decisions |
| POST | `/api/cleanup/candidates/{id}/decision` | keep / investigate / assign / retire (+ optional `safety_confirmations`) |
| POST | `/api/cleanup/candidates/bulk-decision` | Bulk assign / investigate only |
| POST | `/api/cleanup/plans` | Create immutable retirement plan |
| GET | `/api/cleanup/plans/{id}` | Plan detail + execution attempts |
| POST | `/api/cleanup/plans/{id}/preflight` | Recheck blockers/warnings |
| POST | `/api/cleanup/plans/{id}/approve` | Separate approver marks plan approved |
| POST | `/api/cleanup/plans/{id}/cancel` | Cancel plan (not while executing) |
| POST | `/api/cleanup/plans/{id}/execute` | Narrow adapters (requires flags + `confirm_phrase=DELETE`) |
| POST | `/api/cleanup/plans/{id}/verify-savings` | Bill-verified savings after live provider-verified completion (not after simulate-only) |
| GET/POST | `/api/cleanup/schedules` | Discovery schedule UI always available; worker runs only when `CLEANUP_AUTO_SCHEDULE_ENABLED` |

Aliased under `/api/devops/cleanup/*`.

## Safety

- Discovery identity separate from executor; live delete uses cloud-account assume-role / static ref
- Dependency coverage records Passed / Blocked / Unknown (unknown ≠ absent; unknowns block execution)
- Protected/DR/retention signals block eligibility
- IaC ownership unknown remains an execution blocker until operator confirms unmanaged / source-of-truth change
- Reattached resources lose eligibility; history preserved
- Expired Keep exceptions return to owner review
- Never show a green “Safe to delete” badge
- Partial batch failure stops remaining actions; a later execute on the same plan skips candidates that already succeeded or completed simulation
- Execute accepts optional `Idempotency-Key` so double-submits replay the first result instead of starting a second delete pass

## Configuration

See [CONFIGURATION.md](./CONFIGURATION.md#resource-cleanup-lifecycle-cloud-rcl-01).
