package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The browser reads the Terraform state and sends only what is below. The file can hold passwords, so it never
// reaches the server, and nothing of it is saved.

type codeResource struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Address string `json:"address"` // the name in Terraform
	Type    string `json:"type"`
	SizeGB  int    `json:"size_gb"`
	Part    bool   `json:"part"` // made by another resource, such as the first disk of a server
}

type liveResource struct {
	Number int
	Kind   string
	ID     string
	Name   string
	Type   string
	SizeGB int
	Group  bool // an automatic group made it, so Terraform does not list it
	Gone   bool
}

type terraformDifference struct {
	State   string `json:"state"` // missing, not_in_code or changed
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	ID      string `json:"id"`
	Number  int    `json:"resource"`
	Words   string `json:"words"`
	Suggest string `json:"suggest"`
}

var comparedKinds = []string{"server", "disk", "database", "load balancer", "address", "nat"}

func compareTerraform(code []codeResource, live []liveResource) []terraformDifference {
	byID, inCode := map[string]liveResource{}, map[string]bool{}
	for _, r := range live {
		if !r.Gone {
			byID[strings.ToLower(r.ID)] = r
		}
	}
	missing, changed, extra := []terraformDifference{}, []terraformDifference{}, []terraformDifference{}
	for _, c := range code {
		id := strings.ToLower(strings.TrimSpace(c.ID))
		if id == "" || !slices.Contains(comparedKinds, c.Kind) || inCode[id] {
			continue
		}
		inCode[id] = true
		r, ok := byID[id]
		if c.Part {
			continue
		}
		if !ok {
			missing = append(missing, terraformDifference{State: "missing", Kind: c.Kind, Name: c.Address, ID: c.ID, Words: "Terraform knows it, but it was not found in the cloud.", Suggest: "Somebody may have deleted it by hand. Run a plan: Terraform would make it again."})
			continue
		}
		words := []string{}
		liveType, _, _ := strings.Cut(r.Type, " ")
		if c.Type != "" && liveType != "" && !strings.EqualFold(c.Type, liveType) {
			words = append(words, fmt.Sprintf("Type is %s in Terraform and %s in the cloud.", c.Type, liveType))
		}
		if c.SizeGB > 0 && r.SizeGB > 0 && c.SizeGB != r.SizeGB {
			words = append(words, fmt.Sprintf("Size is %d GB in Terraform and %d GB in the cloud.", c.SizeGB, r.SizeGB))
		}
		if len(words) > 0 {
			changed = append(changed, terraformDifference{State: "changed", Kind: c.Kind, Name: c.Address, ID: c.ID, Number: r.Number, Words: strings.Join(words, " "), Suggest: "Put the value you want into the code. Otherwise the next apply changes it back."})
		}
	}
	for _, r := range live {
		if r.Gone || r.Group || !slices.Contains(comparedKinds, r.Kind) || inCode[strings.ToLower(r.ID)] {
			continue
		}
		extra = append(extra, terraformDifference{State: "not_in_code", Kind: r.Kind, Name: firstNonEmpty(r.Name, r.ID), ID: r.ID, Number: r.Number, Words: "It is in the cloud, but not in this Terraform file.", Suggest: "Find out who made it. Take it into Terraform, or ask its owner whether it is still needed."})
	}
	return append(append(missing, changed...), extra...)
}

// terraformCompareHandler: GET lists the accounts, POST compares one of them with the sent list.
func terraformCompareHandler(w http.ResponseWriter, r *http.Request) {
	enableCORS(w)
	if r.Method == http.MethodOptions {
		handleOptions(w, r)
		return
	}
	userID, ok := requireDevopsUser(w, r)
	if !ok {
		return
	}
	accounts, read := []namedID{}, map[int]*time.Time{}
	err := eachRow(`SELECT a.id, COALESCE(NULLIF(a.display_name, ''), a.account_id), (SELECT MAX(c.finished_at) FROM cloud_reads c WHERE c.cloud_account_id = a.id AND c.state = 'done') FROM cloud_accounts a WHERE a.project_id = ANY(string_to_array($1, ',')::int[]) AND LOWER(a.provider) = 'aws' ORDER BY 2`, []any{joinNumbers(openProjectIDs(userID))}, func(scan func(...any) error) error {
		one, at := namedID{}, (*time.Time)(nil)
		if err := scan(&one.ID, &one.Name, &at); err != nil {
			return err
		}
		accounts, read[one.ID] = append(accounts, one), at
		return nil
	})
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The cloud accounts could not be loaded.", err)
		return
	}
	if r.Method == http.MethodGet {
		_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "accounts": accounts})
		return
	}
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		AccountID int            `json:"account_id"`
		Items     []codeResource `json:"items"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&body) != nil || len(body.Items) == 0 || len(body.Items) > 20000 {
		writeAPIError(w, r, http.StatusBadRequest, "This file has no resources that we can compare.", nil)
		return
	}
	readAt, known := read[body.AccountID]
	if !known {
		writeAPIError(w, r, http.StatusNotFound, "This cloud account was not found.", nil)
		return
	}
	if readAt == nil {
		writeAPIError(w, r, http.StatusConflict, "This account was never read. Open Cut my cloud cost and read it first.", nil)
		return
	}
	live := []liveResource{}
	err = eachRow(`SELECT id, service_type, resource_id, display_name, COALESCE(facts_json, '{}'), COALESCE(tags_json, '{}'), gone_at IS NOT NULL FROM cloud_resources WHERE cloud_account_ref = $1 ORDER BY service_type, display_name LIMIT 20000`, []any{body.AccountID}, func(scan func(...any) error) error {
		one, facts, tags := liveResource{}, "", ""
		if err := scan(&one.Number, &one.Kind, &one.ID, &one.Name, &facts, &tags, &one.Gone); err != nil {
			return err
		}
		var known struct {
			Type string `json:"type"`
			Size int    `json:"size_gb"`
		}
		if json.Unmarshal([]byte(facts), &known) == nil {
			one.Type, one.SizeGB = known.Type, known.Size
		}
		one.Group = strings.Contains(tags, `"aws:autoscaling:groupName"`)
		live = append(live, one)
		return nil
	})
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The cloud resources could not be loaded.", err)
		return
	}
	found := compareTerraform(body.Items, live)
	AppendAuditLog(&userID, "terraform_compared", "cloud_account", strconv.Itoa(body.AccountID), countOf(len(found), "difference", "differences"))
	_ = writeJSONResponse(w, http.StatusOK, map[string]any{"status": "ok", "differences": firstItems(found, 500), "total": len(found), "read_at": readAt})
}
