# CLOUD-RCL-01 — Resource Cleanup Lifecycle

Identify potentially unused resources, verify dependencies and ownership, and track reviewed retirement safely. **MVP is discovery and owner review only — no automatic deletion.**

## Phases

| Phase | Scope | Status |
| --- | --- | --- |
| 1 | Read-only discovery + owner Keep / Investigate / Assign / Retire | Implemented |
| 2 | Retirement plan generation, irreversibility ack, preflight | Implemented (execution still disabled) |
| 3 | Narrow execution adapters after recovery drills | Gated — `CLEANUP_EXECUTION_ENABLED` |

## Navigation

Infrastructure → **Cleanup** (`/cleanup`)

- `/cleanup` — summary cards, candidates, plans
- `/cleanup/[id]` — candidate detail + review drawer
- `/cleanup/new` — propose retirement plan
- `/cleanup/plan/[id]` — plan detail + preflight (Execute disabled)

## Pilot rules

- Unattached block volumes (evidence window default 14 days, configurable)
- Unassociated static addresses

“Unattached”, “idle”, or “old” is evidence for review, **not** permission to delete. Scan gaps mark evidence incomplete. Owner silence never becomes consent.

## API

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/api/cleanup` | Summary + candidates + plans |
| POST | `/api/cleanup/scan` | Run discovery against cloud inventory |
| GET | `/api/cleanup/candidates` | List candidates |
| GET | `/api/cleanup/candidates/{id}` | Detail + dependency checks + decisions |
| POST | `/api/cleanup/candidates/{id}/decision` | keep / investigate / assign / retire |
| POST | `/api/cleanup/plans` | Create immutable retirement plan |
| GET | `/api/cleanup/plans/{id}` | Plan detail |
| POST | `/api/cleanup/plans/{id}/preflight` | Recheck blockers/warnings |
| POST | `/api/cleanup/plans/{id}/execute` | **Disabled in MVP** |

Aliased under `/api/devops/cleanup/*`.

## Safety

- Read-only discovery; execution endpoint returns conflict unless Phase 3 flag is set
- Dependency coverage records Passed / Blocked / Unknown (unknown ≠ absent)
- Protected/DR/retention signals block eligibility
- IaC ownership unknown remains an execution blocker
- Reattached resources lose eligibility; history preserved
- Expired Keep exceptions return to owner review
- Never show a green “Safe to delete” badge

## Configuration

See [CONFIGURATION.md](./CONFIGURATION.md#resource-cleanup-lifecycle-cloud-rcl-01).
