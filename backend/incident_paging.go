package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"strings"
	"time"
)

// What happened to a page on one channel. An empty value is an older page, saved before results were kept.
const (
	channelSending   = "sending"
	channelDelivered = "delivered"
	channelFailed    = "failed"
	channelNotSetUp  = "not_set_up"
	channelTurnedOff = "turned_off"
)

const (
	pageLongestTries = 5
	pageSendingLimit = 2 * time.Minute
)

// incidentPage is one person paged at one level. UserID 0 records that the level had nobody.
type incidentPage struct {
	ID         int
	IncidentID int
	UserID     int
	Level      string
	Reason     string
	App        string
	Email      string
	Tries      int
	PagedAt    time.Time
	TriedAt    time.Time
}

// reached says whether the page left OpsTrellis. A notice in the app alone does not wake anyone.
func (p incidentPage) reached() bool {
	return p.UserID > 0 && (p.Email == channelDelivered || (p.Email == "" && p.App == ""))
}

// retryDue says whether to send again: a failed email with growing waits, or one that was never set up and now is.
func (p incidentPage) retryDue(now time.Time) bool {
	if p.UserID <= 0 {
		return false
	}
	switch p.Email {
	case channelSending:
		return now.Sub(p.TriedAt) >= pageSendingLimit
	case channelNotSetUp:
		return emailIsSetUp()
	case channelFailed:
		return p.Tries < pageLongestTries && now.Sub(p.TriedAt) >= time.Minute<<max(p.Tries-1, 0)
	}
	return false
}

func emailIsSetUp() bool { return strings.TrimSpace(os.Getenv("SMTP_HOST")) != "" }

// pagingCalls are replaceable in tests.
type pagingCalls struct {
	Pages      func(incidentID int) ([]incidentPage, error)
	Save       func(page incidentPage) (int, error)
	ClearEmpty func(incidentID int, level string) error
	People     func(item *requestIncident, level string) []int
	Notice     func(userID, projectID int, kind, message string) string
	Email      func(userID int, kind, subject, message string) string
}

var paging = pagingCalls{
	Pages: loadIncidentPages, Save: saveIncidentPage, ClearEmpty: clearEmptyIncidentLevel,
	People: incidentLevelPeople, Notice: sendPageNotice, Email: sendPageEmail,
}

// pageIncidentLevels pages every level that is due. While nobody was reached it goes on to the next level at once.
func pageIncidentLevels(item *requestIncident, now time.Time, afterMinutes int) error {
	pages, err := paging.Pages(item.ID)
	if err != nil {
		return err // Without the list, people would be paged again.
	}
	due := len(escalationLevelsDue(now.Sub(item.CreatedAt), afterMinutes))
	reached := false
	for i, level := range []string{"primary", "secondary", "manager"} {
		if i >= due && reached {
			break
		}
		if pages, err = pageIncidentLevel(item, level, pages, now, afterMinutes); err != nil {
			return err
		}
		for _, page := range pages {
			reached = reached || page.reached()
		}
	}
	return nil
}

func pageIncidentLevel(item *requestIncident, level string, pages []incidentPage, now time.Time, afterMinutes int) ([]incidentPage, error) {
	paged := map[int]bool{}
	hadPeople, wasEmpty := false, false
	for i := range pages {
		paged[pages[i].UserID] = true
		if pages[i].Level != level {
			continue
		}
		if pages[i].UserID <= 0 {
			wasEmpty = true
			continue
		}
		hadPeople = true
		if pages[i].retryDue(now) {
			page, err := sendIncidentPage(item, pages[i], now)
			if err != nil {
				return pages, err
			}
			pages[i] = page
		}
	}
	if hadPeople {
		return pages, nil
	}
	reason := map[string]string{
		"primary":   "New unacknowledged " + strings.ToUpper(item.Severity) + " incident.",
		"secondary": fmt.Sprintf("Primary did not acknowledge within %d minutes.", afterMinutes),
		"manager":   fmt.Sprintf("Still unacknowledged after %d minutes.", 2*afterMinutes),
	}[level]
	if now.Sub(item.CreatedAt) < time.Duration(afterMinutes)*time.Minute && level != "primary" {
		reason = "Nobody was reached at the level before this one."
	}
	found := 0
	for _, id := range paging.People(item, level) {
		if id <= 0 {
			continue
		}
		found++
		if paged[id] {
			continue // Already paged at another level.
		}
		page, err := sendIncidentPage(item, incidentPage{IncidentID: item.ID, UserID: id, Level: level, Reason: reason, PagedAt: now}, now)
		if err != nil {
			return pages, err
		}
		paged[id] = true
		pages = append(pages, page)
	}
	if found > 0 && wasEmpty {
		return pages, paging.ClearEmpty(item.ID, level)
	}
	if found == 0 && !wasEmpty {
		empty := incidentPage{IncidentID: item.ID, Level: level, Reason: "no one to page at this level", PagedAt: now, TriedAt: now}
		_, err := paging.Save(empty)
		return append(pages, empty), err
	}
	return pages, nil
}

// sendIncidentPage saves the page before it is sent, so a stop half way does not lose it, and then saves the result.
func sendIncidentPage(item *requestIncident, page incidentPage, now time.Time) (incidentPage, error) {
	page.Email = channelSending
	page.Tries++
	page.TriedAt = now
	id, err := paging.Save(page)
	if err != nil {
		return page, err
	}
	page.ID = id
	number := firstNonEmpty(item.IncidentNumber, formatIncidentNumber(item.ID))
	kind, subject := "incident_escalation", "Incident "+number+" needs acknowledgement"
	message := fmt.Sprintf("%s (%s, %s): %s Acknowledge it in the incident view.", number, item.Severity, page.Level, firstNonEmpty(item.Summary, page.Reason))
	if page.Level == "major" {
		kind, subject, message = "major_incident", "Major incident "+number, page.Reason
	}
	if page.App != channelDelivered {
		projectID := 0
		if item.ProjectID != nil {
			projectID = *item.ProjectID
		}
		page.App = paging.Notice(page.UserID, projectID, kind, message)
	}
	page.Email = paging.Email(page.UserID, kind, subject, message)
	_, err = paging.Save(page)
	return page, err
}

func sendPageNotice(userID, projectID int, kind, message string) string {
	var project *int
	if projectID > 0 {
		project = &projectID
	}
	if err := InsertUserNotification(userID, nil, project, kind, message); err != nil {
		log.Printf("[Escalation] notice user=%d: %v", userID, err)
		return channelFailed
	}
	return channelDelivered
}

// sendPageEmail sends now, not through the queue, so the page shows what really happened.
func sendPageEmail(userID int, kind, subject, message string) string {
	if !emailIsSetUp() {
		return channelNotSetUp
	}
	if !UserWantsEmailForKind(userID, kind) {
		return channelTurnedOff
	}
	user, err := GetUserByID(userID)
	if err != nil {
		log.Printf("[Escalation] user=%d could not be read: %v", userID, err)
		return channelFailed
	}
	if user == nil || strings.TrimSpace(user.Email) == "" {
		return channelNotSetUp
	}
	if err := SendEmail(user.Email, subject, message); err != nil {
		log.Printf("[Escalation] email user=%d: %v", userID, err)
		return channelFailed
	}
	return channelDelivered
}

func incidentLevelPeople(item *requestIncident, level string) []int {
	switch level {
	case "primary":
		return oncallUsersToPage(item)
	case "secondary":
		return oncallBackupUsersToPage(item)
	}
	return managersOf(oncallUsersToPage(item))
}

func loadIncidentPages(incidentID int) ([]incidentPage, error) {
	if DB == nil {
		return nil, nil
	}
	rows, cancel, err := queryRowsWithTimeout(`
		SELECT id, incident_id, user_id, level, reason, app_result, email_result, tries, paged_at, tried_at
		FROM incident_page_events WHERE incident_id = $1 ORDER BY id`, incidentID)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []incidentPage{}
	for rows.Next() {
		var page incidentPage
		var tried sql.NullTime
		if err := rows.Scan(&page.ID, &page.IncidentID, &page.UserID, &page.Level, &page.Reason, &page.App, &page.Email, &page.Tries, &page.PagedAt, &tried); err != nil {
			return nil, err
		}
		page.TriedAt = tried.Time
		out = append(out, page)
	}
	return out, rows.Err()
}

func saveIncidentPage(page incidentPage) (int, error) {
	if DB == nil {
		return page.ID, nil
	}
	if page.ID > 0 {
		_, err := execContext(`UPDATE incident_page_events SET app_result = $2, email_result = $3, tries = $4, tried_at = $5 WHERE id = $1`,
			page.ID, page.App, page.Email, page.Tries, page.TriedAt.UTC())
		return page.ID, err
	}
	err := queryRowContext(`
		INSERT INTO incident_page_events (incident_id, user_id, level, reason, after_hours, paged_at, app_result, email_result, tries, tried_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id`,
		page.IncidentID, page.UserID, page.Level, page.Reason, isAfterHours(page.PagedAt, pagedPersonLocation(page.UserID)), page.PagedAt.UTC(),
		page.App, page.Email, page.Tries, page.TriedAt.UTC()).Scan(&page.ID)
	return page.ID, err
}

func clearEmptyIncidentLevel(incidentID int, level string) error {
	_, err := execContext(`DELETE FROM incident_page_events WHERE incident_id = $1 AND level = $2 AND user_id = 0`, incidentID, level)
	return err
}

func pagedPersonLocation(userID int) *time.Location {
	if userID <= 0 {
		return time.UTC
	}
	var teamID int
	if err := queryRowContext(`SELECT team_id FROM oncall_roster WHERE user_id = $1 ORDER BY position, team_id LIMIT 1`, userID).Scan(&teamID); err != nil {
		teamID = 0
	}
	loc, err := time.LoadLocation(resolveOncallTimezone(0, teamID, ""))
	if err != nil {
		return time.UTC
	}
	return loc
}

// pageResultWords says in plain words what happened to one page.
func pageResultWords(page incidentPage) string {
	switch page.Email {
	case channelDelivered:
		return "Email sent."
	case channelFailed:
		return "The email failed."
	case channelNotSetUp:
		return "No email was sent because email is not set up."
	case channelTurnedOff:
		return "No email was sent because this person turned these emails off."
	case channelSending:
		return "The email has not been confirmed yet."
	}
	return ""
}

type incidentPagingState struct {
	State  string `json:"state"` // reached, not_reached, not_paged or unknown
	Detail string `json:"detail"`
}

func incidentPagingSummary(incidentID int) incidentPagingState {
	pages, err := paging.Pages(incidentID)
	if err != nil {
		log.Printf("[Escalation] pages of incident %d: %v", incidentID, err)
		return incidentPagingState{State: "unknown", Detail: "The pages for this incident could not be read."}
	}
	if len(pages) == 0 {
		return incidentPagingState{State: "not_paged"}
	}
	people, notices := 0, 0
	last := ""
	for _, page := range pages {
		if page.reached() {
			return incidentPagingState{State: "reached"}
		}
		if page.UserID > 0 {
			people++
			last = pageResultWords(page)
			if page.App == channelDelivered {
				notices++
			}
		}
	}
	if people == 0 {
		return incidentPagingState{State: "not_reached", Detail: "Nobody is on call for this incident."}
	}
	if notices > 0 {
		last += " A notice is waiting in the app."
	}
	return incidentPagingState{State: "not_reached", Detail: last}
}

// onOneInstance runs a timer on one copy of the API. The other copies skip this turn.
func onOneInstance(name string, run func()) {
	if DB == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := DB.Conn(ctx)
	if err != nil {
		log.Printf("[Timers] %s: %v", name, err)
		return
	}
	defer func() { _ = conn.Close() }()
	free := false
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(hashtext($1))`, "timer:"+name).Scan(&free); err != nil {
		log.Printf("[Timers] %s: %v", name, err)
		return
	}
	if !free {
		return
	}
	defer func() {
		if _, err := conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock(hashtext($1))`, "timer:"+name); err != nil {
			log.Printf("[Timers] %s: release: %v", name, err)
		}
	}()
	run()
}
