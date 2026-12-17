package main

import (
	"fmt"
	"log"
	"strings"
)

// Opt-in automatic rollback for change_regression incidents.
//
//   - Service must have service_map.auto_rollback = true.
//   - Telemetry Unknown (no latest sample with signal) => refuse and record why.
//   - Production: only PREPARES the rollback plan; a person still confirms through the guarded
//     POST /api/devops/incidents/:id/rollback (NF-05 guarded confirm). Skipped when
//     auto_rollback_nonprod_only is set.
//   - Non-production: executes executeChangeSHARollback (records an emergency CHG; OpsTrellis
//     never applies the revision itself).

type autoRollbackOutcome struct {
	Action string // skipped | refused | prepared | executed | blocked
	Detail string
}

func changeTelemetryKnown(change changeRequestRecord) bool {
	return change.LatestMetrics != nil && metricsHasSignal(*change.LatestMetrics)
}

func decideAutoRollback(svc *serviceMapEntry, change changeRequestRecord) autoRollbackOutcome {
	if svc == nil || svc.AutoRollback == nil || !*svc.AutoRollback {
		return autoRollbackOutcome{Action: "skipped", Detail: "service has not opted in to automatic rollback"}
	}
	prod := canonicalEnvironmentKey(change.Environment) == "prod"
	if prod && svc.AutoRollbackNonprodOnly != nil && *svc.AutoRollbackNonprodOnly {
		return autoRollbackOutcome{Action: "skipped", Detail: "automatic rollback is limited to non-production for this service"}
	}
	if !changeTelemetryKnown(change) {
		return autoRollbackOutcome{Action: "refused", Detail: "telemetry is Unknown for this change, so no automatic rollback was attempted"}
	}
	if prod {
		return autoRollbackOutcome{Action: "prepared"}
	}
	return autoRollbackOutcome{Action: "executed"}
}

func maybeAutoRollbackAfterRegression(change changeRequestRecord, incident *requestIncident) autoRollbackOutcome {
	if incident == nil || DB == nil {
		return autoRollbackOutcome{Action: "skipped"}
	}
	svc := lookupServiceMap(change.Service, change.Repo, change.Environment)
	outcome := decideAutoRollback(svc, change)
	switch outcome.Action {
	case "skipped":
		return outcome
	case "refused":
		recordAutoRollbackNote(incident, change, outcome)
		return outcome
	}
	plan, err := planChangeSHARollback(incident.ID, change.ID)
	if err != nil || plan == nil || !plan.Allowed {
		detail := "rollback plan is not allowed"
		if err != nil {
			detail = err.Error()
		} else if plan != nil && plan.BlockReason != "" {
			detail = plan.BlockReason
		}
		outcome = autoRollbackOutcome{Action: "blocked", Detail: detail}
		recordAutoRollbackNote(incident, change, outcome)
		return outcome
	}
	if outcome.Action == "prepared" {
		outcome.Detail = fmt.Sprintf("rollback to %s is prepared; a manager must confirm it with the guarded rollback action on the incident", plan.PreviousSHA)
		recordAutoRollbackNote(incident, change, outcome)
		return outcome
	}
	rolled, _, execErr := executeChangeSHARollback(0, incident.ID, change.ID)
	if execErr != nil {
		outcome = autoRollbackOutcome{Action: "blocked", Detail: execErr.Error()}
	} else {
		outcome.Detail = "recorded rollback to " + plan.PreviousSHA
		if rolled != nil {
			outcome.Detail += " as " + rolled.ChangeNumber
		}
	}
	recordAutoRollbackNote(incident, change, outcome)
	return outcome
}

func recordAutoRollbackNote(incident *requestIncident, change changeRequestRecord, outcome autoRollbackOutcome) {
	note := fmt.Sprintf("[auto-rollback:%s] %s", outcome.Action, strings.TrimSpace(outcome.Detail))
	log.Printf("[Auto Rollback] incident=%s change=%s %s", incident.IncidentNumber, change.ChangeNumber, note)
	_, _ = execContext(`
		UPDATE request_incidents
		SET notes = CASE WHEN COALESCE(notes, '') = '' THEN $2 ELSE notes || E'\n' || $2 END, updated_at = CURRENT_TIMESTAMP
		WHERE id = $1
	`, incident.ID, note)
	AppendAuditLog(nil, "auto_rollback_"+outcome.Action, "request_incident", fmt.Sprintf("%d", incident.ID), note)
}
