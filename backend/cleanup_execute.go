package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

func cleanupExecutionMode() string {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("CLEANUP_EXECUTION_MODE")))
	if mode == "live" {
		return "live"
	}
	return "simulate"
}

func cleanupLiveDeleteEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("CLEANUP_LIVE_DELETE")))
	return v == "1" || v == "true" || v == "yes"
}

func cleanupRequireSeparateApprover() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("CLEANUP_REQUIRE_SEPARATE_APPROVER")))
	if v == "" {
		return true
	}
	return v == "1" || v == "true" || v == "yes"
}

func cleanupRecoveryLimitsForType(resourceType string) string {
	switch strings.ToLower(strings.TrimSpace(resourceType)) {
	case "block_volume":
		return "Deleted volume data is unrecoverable unless a verified backup/snapshot already exists. Backup existence does not prove restore success."
	case "static_address":
		return "Released static addresses may be unrecoverable and can be reallocated by the provider to another tenant."
	default:
		return "Recovery is resource-specific. Completed deletion cannot be universally undone."
	}
}

func cleanupAdapterSupportsQuarantine(resourceType string) bool {
	// Pilot adapters have no reversible quarantine action — do not invent tag-only quarantine.
	_ = resourceType
	return false
}

func cleanupPlanStatusLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case cleanupPlanAwaitingApproval:
		return "awaiting approval"
	case cleanupPlanApproved:
		return "approved"
	case cleanupPlanScheduled:
		return "scheduled"
	case cleanupPlanRechecking:
		return "rechecking"
	case cleanupPlanExecuting:
		return "executing"
	case cleanupPlanCompleted:
		return "completed"
	case cleanupPlanPartial:
		return "partial"
	case cleanupPlanFailed:
		return "failed"
	case cleanupPlanCancelled:
		return "cancelled"
	case cleanupPlanInvalidated:
		return "invalidated"
	default:
		return status
	}
}

func cleanupReviewStateLabel(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case cleanupCandDetected:
		return "detected"
	case cleanupCandInvestigating:
		return "investigating"
	case cleanupCandOwnerReview:
		return "in owner review"
	case cleanupCandKept:
		return "kept"
	case cleanupCandRetireProposed:
		return "retirement proposed"
	case cleanupCandRetired:
		return "retired"
	case cleanupCandIneligible:
		return "ineligible"
	default:
		return state
	}
}

func cleanupRuleLabel(ruleID string) string {
	switch strings.ToLower(strings.TrimSpace(ruleID)) {
	case cleanupRuleUnattachedVolume:
		return "Unattached block volume"
	case cleanupRuleUnassociatedIP:
		return "Unassociated static IP address"
	default:
		return ruleID
	}
}

func cleanupDepStatusLabel(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case cleanupDepPassed:
		return "Passed"
	case cleanupDepBlocked:
		return "Blocked"
	default:
		return "Unknown"
	}
}

func cleanupSafetyAckLabel(key string) string {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "iac_unmanaged", "iac_confirmed":
		return "IaC unmanaged / source-of-truth change"
	case "activity_reviewed", "activity_confirmed":
		return "Activity evidence reviewed"
	case "irreversible_effect", "irreversibility_ack":
		return "Irreversible effect acknowledged"
	default:
		return key
	}
}

func cleanupUserFacingError(err error) string {
	if err == nil {
		return "Request could not be completed."
	}
	msg := err.Error()
	msg = strings.TrimPrefix(msg, errCleanupBlocked.Error()+": ")
	msg = strings.TrimPrefix(msg, errCleanupInvalid.Error()+": ")
	msg = strings.TrimPrefix(msg, errCleanupDenied.Error()+": ")
	msg = strings.TrimPrefix(msg, errCleanupNotFound.Error()+": ")
	if msg == "" {
		return "Request could not be completed."
	}
	// Capitalize first letter for operator display.
	runes := []rune(msg)
	if len(runes) > 0 && runes[0] >= 'a' && runes[0] <= 'z' {
		runes[0] = runes[0] - 32
	}
	return string(runes)
}

func approveCleanupPlan(planID, approverUserID int) (*cleanupRetirementPlan, error) {
	plan, err := getCleanupRetirementPlan(planID)
	if err != nil || plan == nil {
		return nil, errCleanupNotFound
	}
	if plan.Status != cleanupPlanAwaitingApproval && plan.Status != cleanupPlanRechecking {
		return nil, fmt.Errorf("%w: this plan cannot be approved while it is %s", errCleanupBlocked, cleanupPlanStatusLabel(plan.Status))
	}
	if !plan.IrreversibilityAck {
		return nil, fmt.Errorf("%w: irreversibility acknowledgement is required before approval", errCleanupBlocked)
	}
	if plan.ExpiresAt != nil && time.Now().After(*plan.ExpiresAt) {
		_ = updateCleanupPlanStatus(plan.ID, cleanupPlanInvalidated)
		return nil, fmt.Errorf("%w: plan expired — regenerate and re-approve", errCleanupBlocked)
	}
	if cleanupRequireSeparateApprover() && plan.OwnerUserID != nil && *plan.OwnerUserID == approverUserID {
		return nil, fmt.Errorf("%w: a separate approver is required (owner cannot approve their own plan)", errCleanupBlocked)
	}
	preflight, status, err := runCleanupPreflight(plan)
	if err != nil {
		return nil, err
	}
	blockers, _ := preflight["blockers"].([]string)
	if len(blockers) > 0 || status == cleanupPlanInvalidated {
		return nil, fmt.Errorf("%w: preflight blockers prevent approval", errCleanupBlocked)
	}
	now := time.Now().UTC()
	if err := markCleanupPlanApproved(plan.ID, approverUserID, now); err != nil {
		return nil, err
	}
	recordCleanupActivity(plan.ProjectID, 0, plan.ID, approverUserID, "plan_approved", "Retirement plan approved.")
	return getCleanupRetirementPlan(plan.ID)
}

func executeCleanupPlan(planID, actorUserID int) (*cleanupRetirementPlan, []cleanupExecutionAttempt, error) {
	if cleanupExecutionDisabled() {
		return nil, nil, fmt.Errorf("%w: execution is turned off until operators enable it in configuration after recovery drills", errCleanupBlocked)
	}
	plan, err := getCleanupRetirementPlan(planID)
	if err != nil || plan == nil {
		return nil, nil, errCleanupNotFound
	}
	if plan.Status != cleanupPlanApproved && plan.Status != cleanupPlanScheduled && plan.Status != cleanupPlanPartial {
		return nil, nil, fmt.Errorf("%w: plan must be approved before execution (currently %s)", errCleanupBlocked, cleanupPlanStatusLabel(plan.Status))
	}
	if !plan.IrreversibilityAck {
		return nil, nil, fmt.Errorf("%w: irreversibility acknowledgement is required", errCleanupBlocked)
	}
	if plan.ExpiresAt != nil && time.Now().After(*plan.ExpiresAt) {
		_ = updateCleanupPlanStatus(plan.ID, cleanupPlanInvalidated)
		return nil, nil, fmt.Errorf("%w: approval expired", errCleanupBlocked)
	}
	if plan.ExecutionWindowStart != nil && time.Now().Before(*plan.ExecutionWindowStart) {
		return nil, nil, fmt.Errorf("%w: execution window has not started", errCleanupBlocked)
	}
	if plan.ExecutionWindowEnd != nil && time.Now().After(*plan.ExecutionWindowEnd) {
		return nil, nil, fmt.Errorf("%w: execution window has ended", errCleanupBlocked)
	}

	mode := cleanupExecutionMode()
	if mode == "live" && !cleanupLiveDeleteEnabled() {
		return nil, nil, fmt.Errorf("%w: live cloud deletion is not enabled in configuration", errCleanupBlocked)
	}

	if err := claimCleanupPlanForExecution(plan.ID); err != nil {
		return nil, nil, err
	}
	recordCleanupActivity(plan.ProjectID, 0, plan.ID, actorUserID, "execution_recheck", "Rechecking attachments, ownership, and holds before execution.")

	alreadyDone := cleanupSuccessfulAttemptByCandidate(plan.ID)
	gate, err := cleanupExecutionGate(plan, alreadyDone)
	if err != nil {
		_ = updateCleanupPlanStatus(plan.ID, cleanupPlanFailed)
		return nil, nil, err
	}
	if len(gate) > 0 {
		_ = updateCleanupPlanStatus(plan.ID, cleanupPlanInvalidated)
		return nil, nil, fmt.Errorf("%w: %s", errCleanupBlocked, strings.Join(gate, "; "))
	}

	_ = updateCleanupPlanStatus(plan.ID, cleanupPlanExecuting)
	attempts := make([]cleanupExecutionAttempt, 0, len(plan.CandidateIDs))
	succeeded := 0
	failed := 0

	for _, cid := range plan.CandidateIDs {
		if prior, ok := alreadyDone[cid]; ok {
			succeeded++
			attempts = append(attempts, prior)
			continue
		}
		cand, cerr := getCleanupCandidate(cid)
		if cerr != nil || cand == nil {
			failed++
			att := insertCleanupExecutionAttempt(cleanupExecutionAttempt{
				PlanID: plan.ID, CandidateID: cid, Status: cleanupAttemptFailed, Mode: mode,
				Error: "Candidate missing at execution time.", ActorUserID: &actorUserID,
				RecoveryNote: "No provider action taken.",
			})
			attempts = append(attempts, att)
			// Partial batch failure stops remaining actions.
			_ = updateCleanupPlanStatus(plan.ID, cleanupPlanPartial)
			recordCleanupActivity(plan.ProjectID, cid, plan.ID, actorUserID, "execution_stopped", "Stopped remaining actions after missing candidate.")
			break
		}
		if cand.IsFixture || cleanupCandidateIsFixture(*cand) {
			failed++
			att := insertCleanupExecutionAttempt(cleanupExecutionAttempt{
				PlanID: plan.ID, CandidateID: cand.ID, ResourceID: cand.ResourceID, ResourceType: cand.ResourceType,
				Status: cleanupAttemptSkipped, Mode: mode, ActorUserID: &actorUserID,
				Error: "Sample resources cannot be executed against cloud resources.",
				RecoveryNote: "Fixtures are demonstration-only and never delete or release provider resources.",
			})
			attempts = append(attempts, att)
			_ = updateCleanupPlanStatus(plan.ID, cleanupPlanPartial)
			recordCleanupActivity(plan.ProjectID, cand.ID, plan.ID, actorUserID, "execution_blocked_fixture", cand.ResourceID)
			break
		}

		att := insertCleanupExecutionAttempt(cleanupExecutionAttempt{
			PlanID: plan.ID, CandidateID: cand.ID, ResourceID: cand.ResourceID, ResourceType: cand.ResourceType,
			Status: cleanupAttemptRechecking, Mode: mode, ActorUserID: &actorUserID,
			RecoveryNote: cleanupRecoveryLimitsForType(cand.ResourceType),
			IntentJSON: mustCleanupJSON(map[string]interface{}{
				"plan_hash": plan.PlanHash, "resource_id": cand.ResourceID, "resource_type": cand.ResourceType,
				"provider": cand.Provider, "account_id": cand.AccountID, "region": cand.Region, "mode": mode,
			}),
		})
		now := time.Now().UTC()
		_ = touchCleanupExecutionAttempt(att.ID, cleanupAttemptExecuting, "", "", false, &now, nil)

		opID, result, execErr := cleanupExecuteOne(cand, mode)
		finished := time.Now().UTC()
		if execErr != nil {
			failed++
			msg := execErr.Error()
			status := cleanupAttemptFailed
			if strings.Contains(strings.ToLower(msg), "timeout") {
				status = cleanupAttemptUnknown
			}
			_ = finishCleanupExecutionAttempt(att.ID, status, opID, mustCleanupJSON(result), msg, false, finished)
			if refreshed, rerr := getCleanupExecutionAttempt(att.ID); rerr == nil && refreshed != nil {
				attempts = append(attempts, *refreshed)
			} else {
				attempts = append(attempts, att)
			}
			_ = updateCleanupPlanStatus(plan.ID, cleanupPlanPartial)
			recordCleanupActivity(plan.ProjectID, cand.ID, plan.ID, actorUserID, "execution_failed", cand.ResourceID+": "+msg)
			break
		}

		absent, verifyErr := cleanupVerifyAbsence(cand, mode)
		if verifyErr != nil {
			failed++
			_ = finishCleanupExecutionAttempt(att.ID, cleanupAttemptUnknown, opID, mustCleanupJSON(result), verifyErr.Error(), false, finished)
			if refreshed, rerr := getCleanupExecutionAttempt(att.ID); rerr == nil && refreshed != nil {
				attempts = append(attempts, *refreshed)
			} else {
				attempts = append(attempts, att)
			}
			_ = updateCleanupPlanStatus(plan.ID, cleanupPlanPartial)
			recordCleanupActivity(plan.ProjectID, cand.ID, plan.ID, actorUserID, "execution_unverified", cand.ResourceID+": "+verifyErr.Error())
			break
		}
		if !absent {
			failed++
			_ = finishCleanupExecutionAttempt(att.ID, cleanupAttemptFailed, opID, mustCleanupJSON(result), "Provider still reports resource present after operation.", false, finished)
			if refreshed, rerr := getCleanupExecutionAttempt(att.ID); rerr == nil && refreshed != nil {
				attempts = append(attempts, *refreshed)
			} else {
				attempts = append(attempts, att)
			}
			_ = updateCleanupPlanStatus(plan.ID, cleanupPlanPartial)
			break
		}

		succeeded++
		if mode == "simulate" {
			result["label"] = "Simulation completed"
			result["resource_retired"] = false
			result["verified_savings"] = false
			_ = finishCleanupExecutionAttempt(att.ID, cleanupAttemptSimulated, opID, mustCleanupJSON(result), "", false, finished)
			// Simulation never retires real inventory or creates verified savings.
			if refreshed, rerr := getCleanupExecutionAttempt(att.ID); rerr == nil && refreshed != nil {
				attempts = append(attempts, *refreshed)
			} else {
				attempts = append(attempts, att)
			}
			recordCleanupActivity(plan.ProjectID, cand.ID, plan.ID, actorUserID, "execution_succeeded", cand.ResourceID+": Simulation completed — no cloud resource was retired.")
		} else {
			_ = finishCleanupExecutionAttempt(att.ID, cleanupAttemptSucceeded, opID, mustCleanupJSON(result), "", true, finished)
			_ = updateCleanupCandidateState(cand.ID, cleanupCandRetired, "", nil, nil)
			_ = markCleanupInventoryRetired(cand)
			if refreshed, rerr := getCleanupExecutionAttempt(att.ID); rerr == nil && refreshed != nil {
				attempts = append(attempts, *refreshed)
			} else {
				attempts = append(attempts, att)
			}
			recordCleanupActivity(plan.ProjectID, cand.ID, plan.ID, actorUserID, "execution_succeeded", cand.ResourceID+" retired (live).")
		}
	}

	final := cleanupPlanCompleted
	if failed > 0 && succeeded > 0 {
		final = cleanupPlanPartial
	} else if failed > 0 && succeeded == 0 {
		final = cleanupPlanFailed
	}
	_ = updateCleanupPlanStatus(plan.ID, final)
	// Simulation and live both leave savings as pending until explicit bill verification.
	_ = updateCleanupPlanSavingsState(plan.ID, cleanupSavingsPending, nil)
	modeLabel := "simulation"
	if mode == "live" {
		modeLabel = "live"
	}
	recordCleanupActivity(plan.ProjectID, 0, plan.ID, actorUserID, "execution_finished", fmt.Sprintf("%s · %s · succeeded=%d failed=%d", cleanupPlanStatusLabel(final), modeLabel, succeeded, failed))

	updated, _ := getCleanupRetirementPlan(plan.ID)
	return updated, attempts, nil
}

func cleanupExecutionGate(plan *cleanupRetirementPlan, alreadyDone map[int]cleanupExecutionAttempt) ([]string, error) {
	blockers := make([]string, 0)
	if alreadyDone == nil {
		alreadyDone = map[int]cleanupExecutionAttempt{}
	}
	for _, cid := range plan.CandidateIDs {
		if _, done := alreadyDone[cid]; done {
			// Already completed for this plan on a prior (partial) run — do not re-gate or re-delete.
			continue
		}
		cand, err := getCleanupCandidate(cid)
		if err != nil || cand == nil {
			blockers = append(blockers, fmt.Sprintf("Candidate %d missing.", cid))
			continue
		}
		if cand.ReviewState == cleanupCandKept || cand.ReviewState == cleanupCandIneligible || cand.ReviewState == cleanupCandRetired {
			blockers = append(blockers, fmt.Sprintf("%s is %s and no longer eligible.", cand.ResourceID, cleanupReviewStateLabel(cand.ReviewState)))
			continue
		}
		if strings.TrimSpace(cand.OwnerName) == "" && cand.OwnerUserID == nil {
			blockers = append(blockers, fmt.Sprintf("%s has unresolved ownership.", cand.ResourceID))
		}
		if !cand.EvidenceComplete {
			blockers = append(blockers, fmt.Sprintf("%s evidence window is incomplete.", cand.ResourceID))
		}
		deps, _ := listCleanupDependencyChecks(cid)
		for _, d := range deps {
			if d.Status == cleanupDepBlocked || d.Status == cleanupDepUnknown {
				statusLabel := "unknown"
				if d.Status == cleanupDepBlocked {
					statusLabel = "blocked"
				}
				blockers = append(blockers, fmt.Sprintf("%s: %s is %s — %s", cand.ResourceID, d.Label, statusLabel, d.Detail))
			}
		}
		// Re-read inventory: reattached / reassociated loses eligibility.
		if reattached, detail := cleanupResourceReattached(cand); reattached {
			_ = markCleanupCandidateIneligible(cand.ID, detail)
			blockers = append(blockers, detail)
		}
	}
	return blockers, nil
}

func cleanupResourceReattached(cand *cleanupCandidate) (bool, string) {
	if DB == nil || cand == nil {
		return false, ""
	}
	var status string
	err := DB.QueryRow(`
		SELECT LOWER(COALESCE(status,'')) FROM cloud_resources
		WHERE LOWER(cloud)=LOWER($1) AND account_id=$2 AND LOWER(region)=LOWER($3) AND resource_id=$4
		ORDER BY updated_at DESC LIMIT 1`,
		cand.Provider, cand.AccountID, cand.Region, cand.ResourceID,
	).Scan(&status)
	if err != nil {
		return false, ""
	}
	if cand.ResourceType == "block_volume" && (strings.Contains(status, "in-use") || strings.Contains(status, "attached")) {
		return true, cand.ResourceID + " reattached after approval — eligibility revoked."
	}
	if cand.ResourceType == "static_address" && (strings.Contains(status, "associated") && !strings.Contains(status, "unassociated")) {
		return true, cand.ResourceID + " reassociated after approval — eligibility revoked."
	}
	return false, ""
}

func cleanupExecuteOne(cand *cleanupCandidate, mode string) (opID string, result map[string]interface{}, err error) {
	result = map[string]interface{}{"mode": mode, "resource_id": cand.ResourceID}
	if mode == "simulate" {
		opID = fmt.Sprintf("sim-%s-%d", cand.ResourceType, time.Now().UnixNano())
		result["provider_action"] = "simulated"
		result["note"] = "Simulate mode recorded intent only — no cloud API delete was sent."
		return opID, result, nil
	}
	return cleanupLiveProviderDelete(cand)
}

func cleanupLiveProviderDelete(cand *cleanupCandidate) (string, map[string]interface{}, error) {
	result := map[string]interface{}{"mode": "live", "resource_id": cand.ResourceID}
	if !strings.EqualFold(cand.Provider, "aws") {
		return "", result, fmt.Errorf("live execution adapter is only implemented for AWS pilot resources")
	}
	if cand.CloudAccountID == nil || *cand.CloudAccountID <= 0 {
		return "", result, fmt.Errorf("candidate is missing onboarded cloud_account_id for live delete")
	}
	cfg, err := cleanupAWSConfigForAccount(*cand.CloudAccountID, cand.Region)
	if err != nil {
		return "", result, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	client := ec2.NewFromConfig(cfg)

	switch cand.ResourceType {
	case "block_volume":
		out, err := client.DeleteVolume(ctx, &ec2.DeleteVolumeInput{VolumeId: aws.String(cand.ResourceID)})
		if err != nil {
			return "", result, sanitizeAWSTestError(err)
		}
		opID := fmt.Sprintf("ec2-delete-volume-%s", cand.ResourceID)
		result["provider_action"] = "DeleteVolume"
		result["aws_result"] = fmt.Sprintf("%v", out)
		return opID, result, nil
	case "static_address":
		out, err := client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{AllocationId: aws.String(cand.ResourceID)})
		if err != nil {
			// AllocationId may be eipalloc-*; some inventories store public IP — try Association path is not supported.
			return "", result, sanitizeAWSTestError(err)
		}
		opID := fmt.Sprintf("ec2-release-address-%s", cand.ResourceID)
		result["provider_action"] = "ReleaseAddress"
		result["aws_result"] = fmt.Sprintf("%v", out)
		return opID, result, nil
	default:
		return "", result, fmt.Errorf("no narrow execution adapter for resource type %s", cand.ResourceType)
	}
}

func cleanupAWSConfigForAccount(cloudAccountID int, region string) (aws.Config, error) {
	item, creds, err := getCloudAccountCredentials(cloudAccountID)
	if err != nil || item == nil || creds == nil {
		return aws.Config{}, fmt.Errorf("cloud account credentials unavailable for live delete")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	region = cleanupFirstNonEmpty(region, "us-east-1")

	switch normalizeCloudAccountAuthMode(creds.AuthMode) {
	case "static_ref":
		cfg, err := awsConfigFromSecretRef(ctx, strings.TrimSpace(os.Getenv(strings.TrimSpace(creds.SecretRef))))
		if err != nil {
			return aws.Config{}, err
		}
		cfg.Region = region
		return cfg, nil
	case "assume_role":
		base, ok := awsBaseConfig(ctx)
		if !ok {
			return aws.Config{}, fmt.Errorf("server AWS credentials required to assume cleanup executor role")
		}
		client := sts.NewFromConfig(base)
		input := &sts.AssumeRoleInput{
			RoleArn:         aws.String(creds.RoleARN),
			RoleSessionName: aws.String("opstrellis-cleanup-executor"),
			DurationSeconds: aws.Int32(900),
		}
		if strings.TrimSpace(creds.ExternalID) != "" {
			input.ExternalId = aws.String(strings.TrimSpace(creds.ExternalID))
		}
		out, err := client.AssumeRole(ctx, input)
		if err != nil {
			return aws.Config{}, sanitizeAWSTestError(err)
		}
		if out == nil || out.Credentials == nil {
			return aws.Config{}, fmt.Errorf("assume role returned no credentials")
		}
		c := out.Credentials
		cfg := base.Copy()
		cfg.Region = region
		cfg.Credentials = credentials.NewStaticCredentialsProvider(
			aws.ToString(c.AccessKeyId),
			aws.ToString(c.SecretAccessKey),
			aws.ToString(c.SessionToken),
		)
		return cfg, nil
	default:
		return aws.Config{}, fmt.Errorf("unsupported cloud account auth mode for live delete")
	}
}

func cleanupVerifyAbsence(cand *cleanupCandidate, mode string) (bool, error) {
	if mode == "simulate" {
		// Simulate skips provider verification and never retires inventory or creates verified savings.
		return true, nil
	}
	if DB == nil {
		return false, fmt.Errorf("database unavailable for provider verification")
	}
	var status string
	var count int
	err := DB.QueryRow(`
		SELECT COUNT(*), COALESCE(MAX(LOWER(status)),'') FROM cloud_resources
		WHERE LOWER(cloud)=LOWER($1) AND account_id=$2 AND resource_id=$3`,
		cand.Provider, cand.AccountID, cand.ResourceID,
	).Scan(&count, &status)
	if err != nil {
		return false, err
	}
	if count == 0 {
		return true, nil
	}
	if strings.Contains(status, "deleted") || strings.Contains(status, "retired") || strings.Contains(status, "released") {
		return true, nil
	}
	// Live path: also ask provider when possible.
	if strings.EqualFold(cand.Provider, "aws") && cand.CloudAccountID != nil {
		absent, perr := cleanupAWSDescribeAbsent(cand)
		if perr != nil {
			return false, perr
		}
		return absent, nil
	}
	return false, fmt.Errorf("resource still present in inventory with status %q", status)
}

func cleanupAWSDescribeAbsent(cand *cleanupCandidate) (bool, error) {
	cfg, err := cleanupAWSConfigForAccount(*cand.CloudAccountID, cand.Region)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := ec2.NewFromConfig(cfg)
	switch cand.ResourceType {
	case "block_volume":
		_, err := client.DescribeVolumes(ctx, &ec2.DescribeVolumesInput{VolumeIds: []string{cand.ResourceID}})
		if err != nil {
			msg := strings.ToLower(err.Error())
			if strings.Contains(msg, "notfound") || strings.Contains(msg, "invalidvolume") {
				return true, nil
			}
			return false, sanitizeAWSTestError(err)
		}
		return false, nil
	case "static_address":
		_, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{AllocationIds: []string{cand.ResourceID}})
		if err != nil {
			msg := strings.ToLower(err.Error())
			if strings.Contains(msg, "notfound") || strings.Contains(msg, "invalidallocation") {
				return true, nil
			}
			return false, sanitizeAWSTestError(err)
		}
		return false, nil
	default:
		return false, fmt.Errorf("no verify adapter for %s", cand.ResourceType)
	}
}

func markCleanupInventoryRetired(cand *cleanupCandidate) error {
	if DB == nil || cand == nil {
		return errCleanupInvalid
	}
	_, err := DB.Exec(`
		UPDATE cloud_resources SET status='retired', updated_at=CURRENT_TIMESTAMP
		WHERE LOWER(cloud)=LOWER($1) AND account_id=$2 AND resource_id=$3`,
		cand.Provider, cand.AccountID, cand.ResourceID,
	)
	return err
}

func cleanupPlanHasLiveVerifiedSuccess(planID int) bool {
	atts, err := listCleanupExecutionAttempts(planID)
	if err != nil {
		return false
	}
	for _, att := range atts {
		if att.Status == cleanupAttemptSucceeded && att.VerifiedAbsent {
			return true
		}
	}
	return false
}

func verifyCleanupPlanSavings(planID, actorUserID int, verifiedMonthly float64, evidence string) (*cleanupRetirementPlan, error) {
	plan, err := getCleanupRetirementPlan(planID)
	if err != nil || plan == nil {
		return nil, errCleanupNotFound
	}
	if plan.Status != cleanupPlanCompleted && plan.Status != cleanupPlanPartial {
		return nil, fmt.Errorf("%w: verify savings only after provider-verified completion", errCleanupBlocked)
	}
	if !cleanupPlanHasLiveVerifiedSuccess(plan.ID) {
		return nil, fmt.Errorf("%w: bill-verified savings require at least one live provider-verified deletion — simulation drills do not create verified savings", errCleanupBlocked)
	}
	if verifiedMonthly < 0 {
		return nil, fmt.Errorf("%w: verified_monthly must be >= 0", errCleanupInvalid)
	}
	if err := updateCleanupPlanSavingsState(plan.ID, cleanupSavingsVerified, &verifiedMonthly); err != nil {
		return nil, err
	}
	note := strings.TrimSpace(evidence)
	if note == "" {
		note = "Bill-verified savings recorded; deletion and savings remain separate states."
	}
	recordCleanupActivity(plan.ProjectID, 0, plan.ID, actorUserID, "savings_verified", note)
	return getCleanupRetirementPlan(plan.ID)
}

func mustCleanupJSON(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}
