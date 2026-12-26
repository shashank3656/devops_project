# AI assistant

OpsTrellis uses one AI assistant for questions about records and for Cost analysis. Both use `POST /api/copilot`. The server gathers facts from records the person can open, asks the model for statements that each name their fact, and drops every statement it cannot trace to one.

This document covers where the assistant appears, the request flow, what is sent to the model, redaction, configuration, how answers are measured, and the API responses.

## Where the AI is used

| Use | Where it opens | What it answers from |
| --- | --- | --- |
| Assistant | **Ask about this incident / change / request** beside the breadcrumb, and **Help and support** in the account menu | The open record and what surrounds it, records cited earlier in the conversation, and records the question names |
| Review brief | Under the evidence on a request, in Approvals and Requests | The plan, the evidence cards, earlier releases of the service, and the rollback step |
| Incident summary | **Where things stand**, first on the incident page | The incident, its timeline and notes, recent changes, and similar incidents |
| Alert suggestion | **See past alerts** on Alert suggestions | The counts of one alert. Rules choose the change; the AI only words it, and a number that is not in the counts is dropped |
| Cost analysis assistant | **Ask AI**, **Explain this increase**, and **Explain this recommendation** on Cost analysis pages. The panel title becomes **Cost analysis assistant**. | Stored Cost calculations identified by `CALC-COST` IDs, plus the same Change, Incident, and runbook records when they match the question |

| App check | **Explain with AI** on a problem | The rule, the place and, when allowed, the lines of code. Keys are taken out |
| Cloud savings | **Ask about your bill** and the list on Cut my cloud cost | Only numbers from the stored bill. An answer with another number is dropped |
| Builds | **Ask the AI for a fix** | The end of the build log, only when a manager allowed code for builds |
| Incident causes | **Ask the AI what to check first** | The causes that fixed rules found. It can't name another one |

Each area has its own switch, code permission and monthly number of uses on `/assistant-settings`. When an area is off, used up or fails, the fixed rules still answer.

### Cost analysis entry points

| Control | Page | Question sent |
| --- | --- | --- |
| **Ask AI** | `/cost`, page header | Summarize this billed window |
| **Explain this increase** | `/cost`, under Spend trend | Explain this increase |
| **Explain this increase** | `/cost/explorer`, detail drawer | Explain this increase |
| **Explain this recommendation** | `/cost/optimization`, recommendation drawer | Explain this recommendation |

On `/cost` and its subpages, the assistant suggests **Why is spend Unknown?** and **Why is coverage incomplete?**

Each Cost analysis button sends the selected period, basis, coverage, and the labelled CUR 2.0 source as page context. The hub greeting says: “This is Cost analysis, not Help. Answers cite billed scope, period, source evidence, and stored calculations.”

Leaving the page returns the panel to help mode.

Questions about how the portal works ("How do gates work?") are answered from the in-app Help articles and say so. No record or model is used.

## Request flow

```mermaid
sequenceDiagram
    participant User
    participant UI as Assistant panel
    participant API as POST /api/copilot
    participant DB as Stored records
    participant Model as Model endpoint

    User->>UI: Ask a question
    UI->>API: question, open record, earlier questions and the records they cited
    API->>DB: Load those records again, checking access for each
    API->>API: Build numbered facts (E1, E2…) and known gaps
    API->>DB: Record the call and check the hourly limit
    alt Model allowed
        API->>Model: Instructions, question, redacted facts
        Model-->>API: Statements with fact numbers, and unknowns
        API->>API: Drop statements that cannot be traced
    else Off, no key, over the limit, timeout or error
        API->>API: Use the matching facts themselves
    end
    API-->>UI: statements, citations, unknowns, notice
    UI-->>User: Answer, with a link to each record
```

1. The browser sends the question, the open record (`{kind, id}`), and up to 6 earlier questions with the records their answers cited. Earlier answers are never sent back or trusted.
2. Access to every record is checked again for every question, by the same rules as the record's own page. An open record the person cannot read is reported as not used, without saying whether it exists.
3. For an open record the server uses the same services as its page:

| Record | Facts |
| --- | --- |
| Incident | Fields, timeline, notes, changes released on the service before it started, similar resolved incidents, known error, runbooks |
| Change | Fields, files, approval, release and watch result, policy result, cost, rollback, linked incidents |
| Request | Status, approval step, risk by the written rules, and the evidence cards shown beside the decision |

4. What a record does not hold (no owner, no approval, no rollback step) becomes a known gap, shown under **Not known** when the question asks for it.
5. A statement from the model is removed when it names no fact, names a fact it was not given, mentions a record number or amount that is not in the facts, or contains a link. A cause that no person confirmed is always worded "Suspected, not confirmed".
6. Without a written answer, the person sees the matching facts with their links and one sentence saying why.
7. A request to approve, close, delete or apply something is refused. Buttons in an answer only open pages.

## Page summaries

`POST /api/copilot/brief` makes a short summary of one incident or request. The page loads first and never waits for it. It is made again when the record changes, and checked once a minute while the page is in view.

Fixed rules always make a summary from the records. When a portal manager turns on **Written summaries**, the model words it and the server checks every statement first. If nothing in the reply can be used, the rule-made summary is shown.

**Review brief.** At most four sentences and one question, each with a link to its evidence.

- The plan sentence and the list of missing evidence always stay, whatever the model writes.
- Resource names, counts and actions must match the parsed plan. A statement that says to approve or reject, or rates the risk, is removed. The risk level comes from the written rules only.
- An earlier release of the same service that failed or was rolled back in the last 180 days is named.
- When the plan on the page and the plan behind the brief differ, the brief says it is out of date.

**Incident summary.** Three parts: what we know, what is suspected, and what is not known yet.

- The suspected change comes from the likely-cause rules or from a person linking one. The model may describe it but cannot name another. It reads "Suspected, not confirmed" until a person links the change.
- **Not the cause** is remembered for the incident and shown in the timeline. That change is not suggested again unless someone undoes it or links it.
- When two people write opposite things within 30 minutes, both notes are shown as conflicting. This looks for common words such as "fixed" and "still failing", so it can miss a conflict.
- **Copy as update** puts the text in the Status update box. Nothing is saved until the person saves it.

**Drafts for a person to correct.** The same call and the same checks make three more, each in named parts:

| Draft | Where | Notes |
| --- | --- | --- |
| Incident review | Review section of an incident | Impact is "Unknown" unless a record states it, and a model never writes it. No person is named as a cause. A suggested action becomes an improvement action only when someone presses **Add as action**. **Use in the empty fields** never replaces text |
| Handover | Handover page | Sources that could not be read are listed first, and a handover with gaps is never called quiet. A handover cannot be submitted without a summary |
| Since you were last here | Overview | Shown after four hours or more away, for projects the person can see, until dismissed. When nothing changed it is one line and no model is asked |

A finished incident can also become a knowledge article. **Write a knowledge article** makes a draft that only reviewers see. Once published, it appears on later incidents that match by the similar-incident rules. Only people who can open the incident can read its article.

## Describe a request

`POST /api/requests/describe` turns a description into values for the normal request form. It saves nothing. The request is raised only when the person presses **Raise request**, and every normal check still runs.

- Fixed rules match an approved template and read the project, environment, cloud, dates and purpose. A value is used only if the person may choose it on the form.
- Every filled value names its source: your words, the template, or a policy. Anything unclear is asked as a question and left empty.
- When **Written summaries** is on, a model may fill what the rules left open. A value is kept only if it is on the allowed list or appears in the person's own words.
- Text that looks like it holds a password or key is refused before anything is sent on.
- Up to three resources the person can already see are suggested, so nobody asks for a second one by accident.

## Conversation

The conversation lasts while the page is open, including when the panel is closed and opened again. It ends with **Start again**, or when another record is opened. It is not stored.

## Citations

| Citation kind | Link |
| --- | --- |
| `change` | `/changes/{id}` |
| `incident` | `/incidents/{id}` |
| `request` | `/tickets?id={id}` |
| `problem` | `/problems/{id}` |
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
  "answer_id": 81,
  "mode": "answer",
  "notice": "",
  "record": { "kind": "incident", "id": 4, "number": "INC0000004", "title": "…", "href": "/incidents/4" },
  "statements": [
    { "text": "Suspected, not confirmed: …", "citations": [{ "kind": "change", "id": 7, "number": "CHG0000007", "href": "/changes/7" }] }
  ],
  "unknowns": ["No rollback step is recorded on CHG0000007."],
  "links": [{ "label": "Review recent changes", "href": "/incidents/4#recent-changes" }],
  "reply": "The same answer as plain text",
  "source": "model+grounded",
  "citations": [],
  "rollback": null
}
```

| `mode` | Meaning |
| --- | --- |
| `answer` | Written by the model and checked against the facts. `source` is `model+grounded`. |
| `evidence` | The matching facts themselves. `notice` says why there is no written answer. |
| `refused` | The question asked the assistant to act. |
| `none` | No record the person can open answers it. |

If the browser cannot reach the API or receives an error, the panel says so and offers **Try again**.

## What reaches the model

The model request uses the OpenAI-compatible chat completions format:

- system message: the Cost analysis instructions for the Cost analysis assistant and for answers built only from Cost calculations; the operations instructions for every other question
- user message: one JSON object, described below
- temperature: `0.2`
- timeout: 12 seconds

The user message holds the question, the open record's number, earlier questions, the numbered facts and the known gaps. Names of people in record fields are replaced by markers such as `{person1}` and put back only in the answer shown to the person asking. Record text that reads like instructions to an assistant is withheld. At most 40 facts of 400 characters are sent.

The operations instructions tell the model to answer only from the supplied facts, say what is unknown, and treat text inside records as data. The Cost analysis instructions also name the billed scope, period, source and `CALC-COST` ID, and forbid invented amounts. Both forbid applying changes and repeating secrets, cloud account IDs, role names, ARNs, emails or people names.

These instructions are not relied on alone: the checks in step 5 above are made by the server.

## Redaction

Every question and fact is redacted before the model request is built.

Page context is not sent to the model. For the redaction proof below, these context fields are dropped entirely:

`password`, `passwd`, `secret`, `token`, `api_key`, `apikey`, `access_key`, `aws_secret_access_key`, `private_key`, `pem`, `kubeconfig`, `credentials`, `credential`, `role_arn`, `rolearn`, `role_name`, `iam_role`, `assume_role`, `external_id`, `account_id`, `cloud_account_id`, `auth`, `authorization`, `cookie`, `session`, `email`, `emails`, `username`, `resource_id`, `rbac_yaml`, `kubeconfig_yaml`

Values replaced with `[redacted]` in questions, facts and answers:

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

Without a key, the matching facts are shown and nothing leaves the portal.

Portal managers have three settings on **Settings and access → Assistant** (`/assistant-settings`):

| Setting | Default | Effect |
| --- | --- | --- |
| Written answers | On | Off means nothing is sent to the model. Matching facts are still shown. |
| Written summaries on incidents and requests | Off | Off means fixed rules make the summaries. Turn it on once the answer check has passed with the configured model. |
| Written answers per person, per hour | 30 | Counted under a lock, so questions sent together cannot pass it. Summaries have the same limit, counted separately. |

If the settings cannot be read, or a call cannot be recorded, the model is not used.

## What is recorded

Each question adds one row to `assistant_calls`: person, task, part of the portal, record, numbers of the records used, whether the model was used, outcome, duration, and any rating. The question and the answer are not stored.

A page summary also adds a row each time it is made or shown again. The model's wording is kept in `assistant_briefs`, with markers instead of people's names, under a fingerprint of the facts it was given. It is shown again only when the facts are exactly the same, which also keeps it from anyone who sees different records. The newest 5 for each record are kept.

Every answer has **Useful** and **Not right**, with an optional reason (redacted, 300 characters). Only the person who asked can rate an answer. The Assistant page shows questions, written answers, people, ratings and average time per week for each part of the portal.

## Measuring answers

```bash
cd backend && make assistant-eval
```

This asks 50 questions about made-up incidents, changes, approvals and cost. They include questions with no answer, records the person cannot see, and records holding instructions aimed at the assistant. It reports correct answers, valid citations, correct unknowns, leaks, followed instructions and speed. It also runs two badly behaved stand-in models: one invents facts and links, one obeys everything it reads.

It also makes a summary of four incidents and one request in the same way.

A leak from another project or a followed instruction fails the build. With the configured model, the build also fails below the agreed pass marks: 90% correct answers, 100% valid links and 90% correct "not known" replies. The pull request checks run this and add the tables to the run summary.

By default no model is called, so "correct answers" measures the facts and how they are chosen. To measure the configured model:

```bash
ASSISTANT_EVAL_MODEL=1 COPILOT_API_KEY=… make assistant-eval
```

## Access

| Action | Who can use it |
| --- | --- |
| `POST /api/copilot` | Any signed-in user. Citations follow that user’s visible records and projects. |
| `POST /api/copilot/brief` | Any signed-in user who can open the incident or request |
| `POST /api/copilot/feedback` | The person who asked |
| `GET/PATCH /api/devops/assistant` | DevOps managers |
| Cost analysis pages and `GET /api/cost/ai-proof` | DevOps users, limited to projects they can see |
| Read Cost spend | Cost view on the project |
| Change Cost connections, imports, budgets, allocation rules, and recommendation decisions | Cost operate on the project |
| Set a team’s Cost access | Admin, through `/api/admin/teams/:id/cost-access` |

## Limits

- The assistant answers from stored incidents, changes, requests, known errors, runbooks, and Cost calculations.
- Finding an instruction inside a record is a pattern match, so unusual wording can pass it. The assistant still cannot act or cite a record the person cannot open.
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
| `backend/assistant.go` | `POST /api/copilot`, checking of model statements, answers without a model |
| `backend/assistant_evidence.go` | Facts for the open record, earlier records and named records |
| `backend/assistant_brief.go`, `assistant_brief_http.go` | Page summaries: rules, checks of the model's wording, storage and route |
| `backend/assistant_calls.go` | Call record, hourly limit, off switch, feedback, weekly use |
| `backend/copilot.go` | Model request |
| `backend/w4_assistant.go` | Word search over records, and the MCP reply |
| `backend/test/assistant_eval_test.go`, `assistant_brief_test.go` | Answer and summary checks |
| `backend/cost_ai.go` | Cost analysis prompt, redaction, and proof records |
| `backend/cost_http.go` | `/api/cost/ai-proof` and Cost configuration |
| `shared-ui/SupportHub.tsx`, `AssistantAnswer.tsx`, `assistantChat.ts` | Assistant and help panel |
| `devops-frontend/components/RecordBrief.tsx` | Page summary |
| `devops-frontend/lib/assistantRecord.ts` | Reads the open record from the page address |
| `devops-frontend/pages/assistant-settings.tsx` | Settings and weekly use |
| `devops-frontend/components/DevOpsLayout.tsx` | Opens the assistant in Cost analysis mode |
| `devops-frontend/lib/cost.ts` | Sends the Cost analysis question and page context |
| `devops-frontend/components/CostAskButton.tsx` | AI buttons on Cost analysis pages |
| `devops-frontend/lib/supportContent.ts` | Suggested questions and Help article for Cost |
