package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Overview uses the same order as the Approvals page: highest risk, then nearest deadline, then oldest.
const (
	workspaceRankHigh    = 1
	workspaceRankMedium  = 2
	workspaceRankUnknown = 3
	workspaceRankLow     = 4
)

// workspaceReason says why an item is in the list, in one plain sentence, and where it belongs in the order.
type workspaceReason struct {
	Rank int
	Text string
	Due  *time.Time
}

func (r workspaceReason) apply(item workspaceQueueItem) workspaceQueueItem {
	item.Rank, item.Reason = r.Rank, r.Text
	if r.Due != nil {
		item.DueAt = r.Due.UTC().Format(time.RFC3339)
	}
	return item
}

func sortWorkspaceQueue(items []workspaceQueueItem) {
	rank := func(item workspaceQueueItem) int {
		if item.Rank == 0 {
			return workspaceRankLow + 1
		}
		return item.Rank
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		if a.DueAt != b.DueAt {
			return a.DueAt != "" && (b.DueAt == "" || a.DueAt < b.DueAt)
		}
		if a.At != b.At {
			return a.At != "" && (b.At == "" || a.At < b.At)
		}
		return false
	})
}

func plainDuration(d time.Duration) string {
	if d < 0 {
		d = -d
	}
	switch {
	case d < time.Minute:
		return "less than a minute"
	case d < time.Hour:
		return countLabel(int(d/time.Minute), "minute", "minutes")
	case d < 48*time.Hour:
		return countLabel(int(d/time.Hour), "hour", "hours")
	default:
		return countLabel(int(d/(24*time.Hour)), "day", "days")
	}
}

func deadlineText(what string, due, now time.Time) string {
	if due.Before(now) {
		return fmt.Sprintf("%s was due %s ago.", what, plainDuration(now.Sub(due)))
	}
	return fmt.Sprintf("%s is due in %s.", what, plainDuration(due.Sub(now)))
}

func approvalWorkspaceReason(item approvalQueueItem, now time.Time) workspaceReason {
	out := workspaceReason{Rank: approvalRiskRank[item.Risk.Level] + workspaceRankHigh, Due: item.DueDate}
	switch {
	case item.Risk.Level == approvalRiskHigh && len(item.Risk.Reasons) > 0:
		out.Text = item.Risk.Reasons[0]
	case item.DueDate != nil && item.DueDate.Before(now.Add(24*time.Hour)):
		out.Text = deadlineText("The decision", *item.DueDate, now)
	case len(item.Risk.Reasons) > 0:
		out.Text = item.Risk.Reasons[0]
	case len(item.Risk.Missing) > 0:
		out.Text = "Risk unknown. " + item.Risk.Missing[0]
	default:
		out.Text = "Low risk. The checks found nothing to review."
	}
	return out
}

func incidentWorkspaceReason(item requestIncident, now time.Time) workspaceReason {
	out := workspaceReason{Rank: workspaceRankMedium, Text: "No response target is recorded."}
	if severityToITSMPriority(item.Severity) == "p1" {
		out.Rank = workspaceRankHigh
	}
	if item.SLA == nil {
		return out
	}
	what := "The first response"
	out.Due = item.SLA.RespondBy
	if item.SLA.RespondedAt != nil {
		what, out.Due = "The fix", item.SLA.ResolveBy
	}
	if out.Due == nil {
		return out
	}
	out.Text = deadlineText(what, *out.Due, now)
	if out.Due.Before(now) {
		out.Rank = workspaceRankHigh
	}
	return out
}

func changeWorkspaceReason(item changeRequestRecord, clashes []changeClash, now time.Time) workspaceReason {
	if workspaceChangeIsFailed(item.Status) {
		return failedWorkspaceReason("The change failed.", item.Environment)
	}
	out := workspaceReason{Rank: workspaceRankMedium, Due: item.CABWindowStart}
	for _, clash := range clashes {
		if clash.Kind == "freeze" {
			out.Rank = workspaceRankHigh
			out.Text = "A deployment freeze covers its planned time."
			return out
		}
	}
	switch {
	case len(clashes) > 0:
		out.Text = "Its planned time overlaps " + clashes[0].Ref + "."
	case strings.EqualFold(strings.TrimSpace(item.Status), "monitoring") && item.WatchUntil != nil:
		out.Due = item.WatchUntil
		if item.WatchUntil.Before(now) {
			out.Text = "Its watch period ended " + plainDuration(now.Sub(*item.WatchUntil)) + " ago. Confirm the result."
		} else {
			out.Text = "It is being watched for another " + plainDuration(item.WatchUntil.Sub(now)) + "."
		}
	case item.CABWindowStart != nil:
		out.Text = "It was planned to start " + plainDuration(now.Sub(*item.CABWindowStart)) + " ago."
		if item.CABWindowStart.After(now) {
			out.Text = "It is planned to start in " + plainDuration(item.CABWindowStart.Sub(now)) + "."
		}
	case item.AssigneeUserID == nil:
		out.Rank, out.Text = workspaceRankUnknown, "Nobody is assigned to it."
	default:
		out.Rank, out.Text = workspaceRankUnknown, "It has no planned time."
	}
	return out
}

func failedWorkspaceReason(text, environment string) workspaceReason {
	if envEqualsProd(environment) {
		return workspaceReason{Rank: workspaceRankHigh, Text: strings.TrimSuffix(text, ".") + " in production."}
	}
	return workspaceReason{Rank: workspaceRankMedium, Text: text}
}
