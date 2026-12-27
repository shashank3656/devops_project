package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// A workflow can make one ticket for each event, in the Jira space of the project or in one Linear team.

var linearAddress = "https://api.linear.app/graphql"

func linearReady() bool {
	return strings.TrimSpace(os.Getenv("LINEAR_API_KEY")) != "" && strings.TrimSpace(os.Getenv("LINEAR_TEAM_ID")) != ""
}

// eventSource is the record behind an event, so two workflows never make two tickets for it.
func eventSource(e platformEvent) string {
	return cutText(e.Kind+"|"+firstNonEmpty(e.Link, e.Title)+"|"+fmt.Sprint(e.RecordID), 400)
}

func ticketText(e platformEvent) (string, string) {
	lines := []string{maskSecrets(e.Title)}
	if e.Service != "" {
		lines = append(lines, "Service: "+e.Service)
	}
	if e.Environment != "" {
		lines = append(lines, "Environment: "+e.Environment)
	}
	if base := strings.TrimRight(DevOpsFrontendURL, "/"); e.Link != "" && base != "" {
		lines = append(lines, "Open it in OpsTrellis: "+base+e.Link)
	}
	lines = append(lines, "An OpsTrellis workflow made this ticket after a person approved it.")
	return cutText(maskSecrets(e.Title), 200), strings.Join(lines, "\n\n")
}

func makeFlowTicket(e platformEvent, person int) (string, int, error) {
	if person <= 0 {
		return "", 0, errors.New("A person must approve a ticket.")
	}
	space, issueType := 0, ""
	_ = queryRowContext(`SELECT m.space_id, m.issue_type_id FROM jira_mappings m JOIN jira_spaces s ON s.id = m.space_id
		WHERE m.portal_project_id = $1 AND s.enabled AND m.issue_type_id <> '' AND (m.portal_service = '' OR LOWER(m.portal_service) = LOWER($2)) ORDER BY (m.portal_service <> '') DESC, m.id LIMIT 1`, e.ProjectID, e.Service).Scan(&space, &issueType)
	system := "Jira"
	if space == 0 {
		if system = "Linear"; !linearReady() {
			return "", 0, errors.New("No ticket tool is connected. Connect a Jira space to this project, or ask an administrator to set up Linear.")
		}
	}
	id := 0
	if err := queryRowContext(`WITH made AS (INSERT INTO flow_tickets (project_id, source, system, title, created_by) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (project_id, source) DO NOTHING RETURNING id)
		SELECT COALESCE((SELECT id FROM made), 0)`, e.ProjectID, eventSource(e), system, cutText(e.Title, 300), person).Scan(&id); err != nil {
		return "", 0, errors.New("The ticket could not be saved.")
	}
	if id == 0 {
		number := ""
		_ = queryRowContext(`SELECT system || ' ' || ticket_key FROM flow_tickets WHERE project_id = $1 AND source = $2`, e.ProjectID, eventSource(e)).Scan(&number)
		return "There is already a ticket for this: " + firstNonEmpty(strings.TrimSpace(number), "look in your ticket tool") + ".", 0, nil
	}
	title, text := ticketText(e)
	key, address, outside := "", "", ""
	var err error
	if system == "Jira" {
		var op jiraOperationView
		op, err = enqueueJiraCreate(person, jiraCreateRequest{SpaceID: space, IssueTypeID: issueType, Summary: title, Description: text, SourceType: "platform_event", SourceID: int(e.ID)})
		outside = op.OperationID
	} else {
		outside, key, address, err = createLinearIssue(title, text)
	}
	if err != nil {
		saveOrLog("A ticket that was not made", `DELETE FROM flow_tickets WHERE id = $1`, id)
		return "", 0, errors.New("The ticket was not made: " + err.Error())
	}
	saveOrLog("A new ticket", `UPDATE flow_tickets SET ticket_key = $2, url = $3, outside_id = $4 WHERE id = $1`, id, key, address, outside)
	if system == "Jira" {
		return "The ticket is on its way to Jira.", id, nil
	}
	return "Made the Linear ticket " + key + ". " + address, id, nil
}

func takeBackTicket(id, _ int) error {
	system, outside := "", ""
	if err := queryRowContext(`SELECT system, outside_id FROM flow_tickets WHERE id = $1`, id).Scan(&system, &outside); err != nil {
		return errors.New("The ticket was not found.")
	}
	if system != "Linear" {
		return errors.New("OpsTrellis can't delete a Jira ticket. Close it in Jira.")
	}
	var answer struct {
		IssueArchive struct {
			Success bool `json:"success"`
		} `json:"issueArchive"`
	}
	if err := askLinear(`mutation($id: String!) { issueArchive(id: $id) { success } }`, map[string]any{"id": outside}, &answer); err != nil {
		return err
	}
	if !answer.IssueArchive.Success {
		return errors.New("Linear did not archive the ticket.")
	}
	_, err := execContext(`DELETE FROM flow_tickets WHERE id = $1`, id)
	return err
}

func createLinearIssue(title, text string) (id, key, address string, err error) {
	var answer struct {
		IssueCreate struct {
			Success bool `json:"success"`
			Issue   struct {
				ID         string `json:"id"`
				Identifier string `json:"identifier"`
				URL        string `json:"url"`
			} `json:"issue"`
		} `json:"issueCreate"`
	}
	err = askLinear(`mutation($input: IssueCreateInput!) { issueCreate(input: $input) { success issue { id identifier url } } }`,
		map[string]any{"input": map[string]any{"teamId": strings.TrimSpace(os.Getenv("LINEAR_TEAM_ID")), "title": title, "description": text}}, &answer)
	if err == nil && (!answer.IssueCreate.Success || answer.IssueCreate.Issue.Identifier == "") {
		err = errors.New("Linear did not accept it.")
	}
	issue := answer.IssueCreate.Issue
	return issue.ID, issue.Identifier, issue.URL, err
}

func askLinear(query string, variables map[string]any, out any) error {
	raw, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, linearAddress, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", strings.TrimSpace(os.Getenv("LINEAR_API_KEY")))
	resp, err := httpClient.Do(req)
	if err != nil {
		return errors.New("Linear did not answer.")
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return errors.New("Linear did not answer.")
	}
	var answer struct {
		Data   json.RawMessage   `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.New("Linear did not accept the key.")
	}
	if json.Unmarshal(body, &answer) != nil || len(answer.Errors) > 0 || resp.StatusCode >= 300 {
		return fmt.Errorf("Linear refused it (status %d).", resp.StatusCode)
	}
	return json.Unmarshal(answer.Data, out)
}
