# Documentation

## Product (read these first)

| Document | What it is |
| --- | --- |
| [**How to use it**](./HOW_TO_USE.md) | Step by step: check my app, cut my cloud cost, builds, workflows, service map, team overview, AI settings |
| [Current flows](./FLOWS.md) | On-call, IAM, change, incident, problem, maintenance, and webhooks, step by step |
| [All features and how they work](./FEATURES.md) | Every shipped feature, who uses it, and the flow |
| [Full API reference](./API.md) | Every HTTP route: method, auth, body, what it does |
| [README](../README.md) | Product picture plus the same two lists |

- [RBAC matrix (BRD-06)](./RBAC_MATRIX.md)
- [RBAC endpoint inventory (BRD-06)](./RBAC_ENDPOINTS.md)

Notion (narrative / BRDs):

| Document | Link |
| --- | --- |
| OpsTrellis — Portal Features and Flows (parent hub) | https://app.notion.com/p/3e50f430ed10816699fec83b1b270288 |
| Change Request, Alert Incidents, and Health Plan (child BRD) | https://app.notion.com/p/3e50f430ed1081adb731c7f64bdfa1b2 |
| W5–W7 Shipped Features (child) | https://app.notion.com/p/3e60f430ed1081599374cdb7a48c56be |
| NF-01 Cloud account onboarding (shipped — DevOps) | https://app.notion.com/p/3e60f430ed10810793f7c3c1ae2d9a82 |
| BRD-07 Cloud resource inventory (shipped — DevOps, read-only) | https://app.notion.com/p/3e60f430ed10810a8e2accfa0ca11116 |
| NF-02 Kubernetes workspace (shipped — DevOps) | https://app.notion.com/p/3e60f430ed1081d2a06ef9c037bbcde3 |
| NF-03 Environment catalog (shipped — DevOps) | https://app.notion.com/p/3e60f430ed1081408816e01b8a36daf9 |
| NF-04 Operator audit trail (shipped — DevOps) | https://app.notion.com/p/3e60f430ed10810298b4d9a214383335 |
| NF-05 Guarded day-2 actions (shipped — DevOps) | https://app.notion.com/p/3e60f430ed1081e3b453fc319f80b588 |

Repo docs for NF-02 and secure cluster onboarding:

| Document | Topic |
| --- | --- |
| [FEATURES.md](./FEATURES.md) | Kubernetes workspace (NF-02) + connection inventory |
| [API.md](./API.md) | `k8s-connections`, `k8s-connections/test` |
| [CONFIGURATION.md](./CONFIGURATION.md) | `K8S_SECRET_REF_*`, encryption, `K8S_SKIP_ENDPOINT_PROBE` |
| [RBAC_ENDPOINTS.md](./RBAC_ENDPOINTS.md) | Manager vs user on K8s onboard routes |
| [TROUBLESHOOTING.md](./TROUBLESHOOTING.md) | Connection test failures |

CLOUD-NET-01 Cloud Connectivity Investigator:

| Document | Topic |
| --- | --- |
| [CLOUD_CONNECTIVITY_INVESTIGATOR.md](./CLOUD_CONNECTIVITY_INVESTIGATOR.md) | Phases, safety, agent install, provider flags |
| [FEATURES.md](./FEATURES.md) | Portal pages and operator flow |
| [API.md](./API.md) | `/api/connectivity*` routes |
| [CONFIGURATION.md](./CONFIGURATION.md) | `CONNECTIVITY_*` env vars |
| `helm/connectivity-agent/` | Outbound probe agent chart |

CLOUD-RCL-01 Resource Cleanup Lifecycle:

| Document | Topic |
| --- | --- |
| [CLOUD_RESOURCE_CLEANUP.md](./CLOUD_RESOURCE_CLEANUP.md) | Discovery, owner review, plans, safety |
| [FEATURES.md](./FEATURES.md) | Portal pages |
| [API.md](./API.md) | `/api/cleanup*` routes |
| [CONFIGURATION.md](./CONFIGURATION.md) | `CLEANUP_*` env vars |

Cost analysis and the Cost analysis assistant:

| Document | Topic |
| --- | --- |
| [AI_ASSISTANT.md](./AI_ASSISTANT.md) | AI assistant flow, model request, redaction, proofs, and configuration |
| [UI_PARTS.md](./UI_PARTS.md) | Shared page parts, the colour and font size limit, and the menu grouped by work |
| [FEATURES.md](./FEATURES.md#cost-analysis-and-the-ai-assistant) | Cost pages, AI entry points, citations, and redaction |
| [FLOWS.md](./FLOWS.md#cost-analysis-assistant) | Steps from an AI button to the cited answer |
| [API.md](./API.md#devops--cost-analysis) | `/api/cost/*`, `/api/cost/ai-proof`, and `POST /api/copilot` |
| [CONFIGURATION.md](./CONFIGURATION.md#cost-analysis-assistant) | `COPILOT_API_KEY`, `OPENAI_API_KEY`, `COPILOT_API_URL`, `COPILOT_MODEL` |
| [RBAC_ENDPOINTS.md](./RBAC_ENDPOINTS.md#cost-analysis) | Cost view and Cost operate |

## Operators

- [Architecture](./ARCHITECTURE.md) - whole-app flow, workflow lifecycle, deployment topology, and system view
- [Tech Stack](./TECH_STACK.md) - frontend, backend, data, deployment, CI/CD, and observability choices
- [Deployment](./DEPLOYMENT.md)
- [Configuration](./CONFIGURATION.md)
- [CI/CD](./CICD.md)
- [Troubleshooting](./TROUBLESHOOTING.md)

## Read by Role

### If you want to understand the app

- [FEATURES.md](./FEATURES.md)
- [API.md](./API.md)
- [README.md](../README.md)
- [Architecture](./ARCHITECTURE.md)
- [Tech Stack](./TECH_STACK.md)

### If you want to deploy it

- [Deployment](./DEPLOYMENT.md)
- [Configuration](./CONFIGURATION.md)
- [CI/CD](./CICD.md)

### If you want to contribute

- [Contributing](../CONTRIBUTING.md)
- [Code of Conduct](../CODE_OF_CONDUCT.md)
- [Support](../SUPPORT.md)
- [Security policy](../SECURITY.md)
- [Architecture](./ARCHITECTURE.md)

## Recommended Reading Order

1. `README.md` in the repo root for the product picture, feature list, and API index
2. [FLOWS.md](./FLOWS.md) for how the current screens work
3. [FEATURES.md](./FEATURES.md) for how every feature works
4. [API.md](./API.md) for every HTTP route
5. [Architecture](./ARCHITECTURE.md) for the system layout and whole-app flow
6. [Tech Stack](./TECH_STACK.md) for the implementation and tooling choices
7. [Configuration](./CONFIGURATION.md) for runtime values and secrets
8. [Deployment](./DEPLOYMENT.md) for Docker Compose or Helm rollout
9. [CI/CD](./CICD.md) for GitHub Actions deployment pipelines
10. [Troubleshooting](./TROUBLESHOOTING.md) when validating or debugging
