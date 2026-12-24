# AI assistant

OpsTrellis uses one AI assistant for in-app help and for Cost analysis. Both use `POST /api/copilot`. The answer is built from records stored in OpsTrellis. When a model is configured, the model rewrites that grounded answer and keeps the stored citations.

This document covers where the assistant appears, the request flow, what is sent to the model, redaction, configuration, and the API responses.

## Where the AI is used

| Use | Where it opens | What it answers from |
| --- | --- | --- |
| Support assistant | Support hub, titled “{portal} assistant” | Stored Change Requests (CHG), Incidents (INC), and runbooks visible to the signed-in user |
| Cost analysis assistant | **Ask AI**, **Explain this increase**, and **Explain this recommendation** on Cost analysis pages. The Support hub title becomes **Cost analysis assistant**. | Stored Cost calculations identified by `CALC-COST` IDs, plus the same Change, Incident, and runbook records when they match the question |

### Cost analysis entry points

| Control | Page | Question sent |
| --- | --- | --- |
| **Ask AI** | `/cost`, page header | Summarize this billed window |
| **Explain this increase** | `/cost`, under Spend trend | Explain this increase |
| **Explain this increase** | `/cost/explorer`, detail drawer | Explain this increase |
| **Explain this recommendation** | `/cost/optimization`, recommendation drawer | Explain this recommendation |

On `/cost` and its subpages, the assistant suggests **Why is spend Unknown?** and **Why is coverage incomplete?**

Each Cost analysis button sends the selected period, basis, coverage, and the labelled CUR 2.0 source as page context. The hub greeting says: “This is Cost analysis, not Help. Answers cite billed scope, period, source evidence, and stored calculations.”

Leaving the page returns the Support hub to help mode.

## Request flow

```mermaid
sequenceDiagram
    participant User
    participant UI as Support hub
    participant API as POST /api/copilot
    participant DB as Stored records
    participant Model as Model endpoint

    User->>UI: Ask a question or choose an AI button
    UI->>API: query, path, title, portal, context
    API->>DB: Find matching CHG, INC, runbook, and Cost calculations
    API->>API: Build grounded reply and citations
    API->>API: Record redaction proof for cost-related requests
    alt Model key configured and citations exist
        API->>API: Remove or redact sensitive values
        API->>Model: System prompt, question, and grounded citations
        Model-->>API: Model reply
        API->>API: Append grounded reply if model reply omits citation IDs
    end
    API-->>UI: reply, source, citations, rollback
    UI-->>User: Answer with citation links
```

1. The browser sends `POST /api/copilot`. The caller must be signed in.
2. The request body is `{ query, path, title, portal, context }`. The Cost analysis assistant sets `context.cost_analysis` to `true` and puts the page details in `context.cost_context`. It also sends the matching Help article title as `context.article` when one exists.
3. The backend searches Change Requests, Incidents, and runbooks the signed-in user may open. Access comes from the user's own grants, by the same rules as the Changes and Incidents lists. The `portal` value in the request does not change it. A user with no projects gets no project records.
4. If the question mentions cost, spend, anomaly, saving, rightsizing, `CALC-COST`, forecast, unallocated, operating bill, Kubernetes, capacity, or request-only, the backend also loads stored Cost calculations for that user.
5. Matching records become citations. Up to 8 sources are kept.
6. A request to apply Terraform, Helm, or cluster changes receives a refusal. The assistant points to the Rollback action, which records an emergency CHG.
7. If no stored record matches, the reply asks for a CHG, INC, CALC-COST, service, or SHA.
8. Cost-related requests save a redaction proof.
9. If citations exist and a model key is configured, the backend calls the model with the grounded catalog answer and its citations.
10. If the model reply does not contain any cited record ID, the grounded reply is appended to it.
11. The Support hub shows the reply and links each citation.

The model is called only when the grounded answer has at least one citation.

## Citations

| Citation kind | Link |
| --- | --- |
| `change` | `/changes/{id}` |
| `incident` | `/incidents/{id}` |
| `runbook` | `/runbooks/{id}/edit` |
| `cost_calculation` | `/cost/optimization?calc={CALC-COST-ID}` |

A Cost calculation citation includes:

- the `CALC-COST` ID
- the finding kind and finding family
- the scope: billed AWS CUR for projects the user can see
- the billing period
- the basis, normally `actual`
- the source: labelled CUR 2.0
- the coverage
- the amount, shown only when coverage is `complete`; otherwise `Unknown`

If a linked Change or Incident has a `previous_sha`, the response can include a rollback suggestion. The assistant does not apply that revision.

## Response

```json
{
  "status": "ok",
  "reply": "Cost analysis from stored calculations. ...",
  "source": "grounded",
  "citations": [
    {
      "kind": "cost_calculation",
      "number": "CALC-COST-…",
      "title": "…",
      "href": "/cost/optimization?calc=CALC-COST-…"
    }
  ],
  "rollback": null
}
```

| `source` | Meaning |
| --- | --- |
| `grounded` | The reply was built from stored records. No model reply was used. |
| `model+grounded` | A configured model produced the reply from the grounded citations. |

If the browser cannot reach the API, is signed out, or receives an error, the Support hub shows a reply from the in-app Help articles.

## What reaches the model

The model request uses the OpenAI-compatible chat completions format:

- system message: the Cost analysis instructions for the Cost analysis assistant and for answers built only from Cost calculations; the operations instructions for every other question
- user message: portal, page title, page path, question, and context
- temperature: `0.2`
- timeout: 12 seconds

The operations instructions tell the model to answer only from the supplied records, name the record ID after every claim, say what is unknown, and call a possible cause “Suspected, not confirmed”. Text inside records is treated as data, so the model is told not to follow requests written in a note, title, or runbook. The same limits on secrets and applying changes apply.

The Cost analysis instructions tell the model to answer only from the provided Cost calculation citations. For each recommendation it should name the billed scope, period, source (labelled CUR 2.0), and `CALC-COST` ID. It must not invent dollar amounts or SKUs that are not on a calculation ID, and it must not apply Terraform, Helm, or cluster changes. It must not ask for or repeat cloud account IDs, IAM role names, passwords, tokens, ARNs, kubeconfigs, emails, or people names.

The context sent with the model call contains the grounded citations, the optional rollback suggestion, and the grounded catalog reply. The original browser context is used to record the redaction proof and is not forwarded as the model context.

## Redaction

Before the model request is built, sensitive content is removed.

Context fields dropped entirely:

`password`, `passwd`, `secret`, `token`, `api_key`, `apikey`, `access_key`, `aws_secret_access_key`, `private_key`, `pem`, `kubeconfig`, `credentials`, `credential`, `role_arn`, `rolearn`, `role_name`, `iam_role`, `assume_role`, `external_id`, `account_id`, `cloud_account_id`, `auth`, `authorization`, `cookie`, `session`, `email`, `emails`, `username`, `resource_id`, `rbac_yaml`, `kubeconfig_yaml`

Values replaced with `[redacted]` in the question, title, path, and remaining context:

- secret assignments such as passwords, tokens, API keys, kubeconfigs, and role ARNs
- ARNs
- JSON Web Tokens
- AWS access key IDs
- email addresses
- cloud resource identifiers such as instance, volume, snapshot, security group, subnet, VPC, and EKS IDs
- 12-digit cloud account IDs

The sharing policy returned by Cost configuration says the assistant shares `CALC-COST` IDs, finding family, coverage, and labelled amounts. It does not share cloud account IDs, role names, role ARNs, passwords, tokens, kubeconfigs, emails, people names, or resource ARNs.

A Cost calculation source that still contains an account ID, ARN, resource identifier, password, role ARN, or kubeconfig is left out of the citations.

## Redaction proof

Cost-related assistant requests write one row to `cost_ai_proofs`. A request is cost-related when its path contains `/cost`, or when the question or page title is about cost.

| Field | Meaning |
| --- | --- |
| `status` | `safe` when nothing was removed. `blocked` when a context field was dropped or a value was replaced with `[redacted]`. |
| `dropped_key_count` | Number of sensitive context fields removed |
| `redacted_count` | Number of `[redacted]` replacements |
| `calc_ids_present` | Whether the sanitized request contains a `CALC-COST-` ID |
| `cost_path` | `true` for stored cost-related proofs |
| `created_at` | Time in UTC |

Proofs store these counts only. Prompts, account IDs, passwords, and role names are not saved.

`GET /api/cost/ai-proof` returns the signed-in DevOps user’s latest 20 proofs:

```json
{
  "safe": 0,
  "blocked": 0,
  "dropped_key_count": 0,
  "proofs": [],
  "note": "Proofs store counts only. Prompts, account IDs, passwords, and role names are never saved."
}
```

`GET /api/cost/configuration` returns the same summary as `ai_proof` and the sharing policy as `ai`.

## Configuration

The model is optional.

| Variable | Purpose |
| --- | --- |
| `COPILOT_API_KEY` | API key for the model endpoint |
| `OPENAI_API_KEY` | Used when `COPILOT_API_KEY` is unset |
| `COPILOT_API_URL` | Chat completions endpoint. Default: `https://api.openai.com/v1/chat/completions` |
| `COPILOT_MODEL` | Model name. Default: `gpt-4o-mini` |

These settings are listed in `config/.env.example`.

When both keys are unset, the model endpoint returns an error, the response cannot be read, or the call exceeds 12 seconds, the user receives the grounded reply built from stored records. The capability register reports the Copilot model as unavailable while both keys are unset.

## Access

| Action | Who can use it |
| --- | --- |
| `POST /api/copilot` | Any signed-in user. Citations follow that user’s visible records and projects. |
| Cost analysis pages and `GET /api/cost/ai-proof` | DevOps users, limited to projects they can see |
| Read Cost spend | Cost view on the project |
| Change Cost connections, imports, budgets, allocation rules, and recommendation decisions | Cost operate on the project |
| Set a team’s Cost access | Admin, through `/api/admin/teams/:id/cost-access` |

## Limits

- The assistant answers from stored Change Requests, Incidents, runbooks, and Cost calculations.
- It refuses requests to apply Terraform, Helm, or cluster changes.
- It does not change infrastructure, pause workloads, or execute a Cost recommendation.
- Refreshing a Cost analysis page does not pull newer provider billing.
- Incomplete billing stays Unknown and is never shown as `$0`.

## Related documentation

- [FEATURES.md](./FEATURES.md#cost-analysis-and-the-ai-assistant): Cost analysis pages and assistant behavior
- [FLOWS.md](./FLOWS.md#cost-analysis-assistant): Cost analysis assistant steps
- [API.md](./API.md#devops--cost-analysis): Cost analysis routes and `/api/cost/ai-proof`
- [CONFIGURATION.md](./CONFIGURATION.md#cost-analysis-assistant): model settings
- [RBAC_ENDPOINTS.md](./RBAC_ENDPOINTS.md#cost-analysis): Cost access checks

## Source files

| File | Role |
| --- | --- |
| `backend/copilot.go` | `POST /api/copilot` handler and model request |
| `backend/w4_assistant.go` | Retrieval of stored records, citations, and grounded replies |
| `backend/cost_ai.go` | Cost analysis prompt, redaction, and proof records |
| `backend/cost_http.go` | `/api/cost/ai-proof` and Cost configuration |
| `shared-ui/SupportHub.tsx` | Support hub and Cost analysis assistant panel |
| `devops-frontend/components/DevOpsLayout.tsx` | Opens the assistant in Cost analysis mode |
| `devops-frontend/lib/cost.ts` | Sends the Cost analysis question and page context |
| `devops-frontend/components/CostAskButton.tsx` | AI buttons on Cost analysis pages |
| `devops-frontend/lib/supportContent.ts` | Suggested questions and Help article for Cost |
