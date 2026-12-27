package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Two ways to end a difference between Terraform and the cloud: write the value of the cloud into the code, or let a
// person put the cloud back. Terraform is never run here, nothing is deleted, and the state file never arrives here.

type terraformFields struct {
	typeKey, sizeKey     string
	typeEffect, sizeKeep string
}

const terraformEffectUnknown = "Unknown. Read the plan before you apply it."

// terraformKnown lists the resources whose values we can change.
var terraformKnown = map[string]terraformFields{
	"aws_instance":    {typeKey: "instance_type", typeEffect: "Going back stops and starts the server."},
	"aws_db_instance": {typeKey: "instance_class", typeEffect: "Going back restarts the database."},
	"aws_ebs_volume":  {typeKey: "type", sizeKey: "size", typeEffect: "Going back does not stop the server, but the disk can be slower for a while.", sizeKeep: "A disk can't be made smaller. Terraform would replace it, and its data would be lost."},
}

var terraformImports = map[string]string{"server": "aws_instance", "disk": "aws_ebs_volume", "database": "aws_db_instance", "load balancer": "aws_lb", "address": "aws_eip", "nat": "aws_nat_gateway"}

type terraformAsk struct {
	AccountID int    `json:"account_id"`
	Resource  int    `json:"resource_id"`
	Address   string `json:"address"`
	Type      string `json:"type"`
	SizeGB    int    `json:"size_gb"`
}

type cloudRow struct {
	ID, Project, Account                      int
	Kind, ResourceID, Name, Type, Environment string
	SizeGB                                    int
	Gone                                      bool
}

func loadCloudRow(userID, id int) (cloudRow, error) {
	c, facts := cloudRow{}, ""
	err := queryRowContext(`SELECT r.id, COALESCE(a.project_id, 0), a.id, r.service_type, r.resource_id, r.display_name, COALESCE(r.environment, ''), COALESCE(r.facts_json, '{}'), r.gone_at IS NOT NULL FROM cloud_resources r JOIN cloud_accounts a ON a.id = r.cloud_account_ref WHERE r.id = $1 AND LOWER(a.provider) = 'aws'`, id).
		Scan(&c.ID, &c.Project, &c.Account, &c.Kind, &c.ResourceID, &c.Name, &c.Environment, &facts, &c.Gone)
	if err != nil || c.Gone || !visibleProjectNumber(userID, c.Project) {
		return c, refuse(http.StatusNotFound, "This resource was not found.")
	}
	var known struct {
		Type string `json:"type"`
		Size int    `json:"size_gb"`
	}
	if json.Unmarshal([]byte(facts), &known) == nil {
		c.Type, _, _ = strings.Cut(known.Type, " ")
		c.SizeGB = known.Size
	}
	return c, nil
}

// terraformChanges compares the values of the code with the values that we read from the cloud.
func terraformChanges(address, codeType string, codeSize int, live cloudRow) (changes []valueChange, effects []string, err error) {
	parts := strings.Split(address, ".")
	fields, known := terraformKnown[parts[0]]
	if parts[0] == "module" {
		return nil, nil, refuse(http.StatusConflict, "This resource comes from a module, so its value is set somewhere else. Change it by hand.")
	}
	if !known || terraformImports[live.Kind] != parts[0] {
		return nil, nil, refuse(http.StatusConflict, "We can change only servers, disks and databases of AWS.")
	}
	if codeType != "" && live.Type != "" && !strings.EqualFold(codeType, live.Type) {
		changes = append(changes, valueChange{fields.typeKey, codeType, live.Type})
		effects = append(effects, fields.typeEffect)
	}
	if fields.sizeKey != "" && codeSize > 0 && live.SizeGB > 0 && codeSize != live.SizeGB {
		changes = append(changes, valueChange{fields.sizeKey, strconv.Itoa(codeSize), strconv.Itoa(live.SizeGB)})
		if codeSize < live.SizeGB {
			effects = append(effects, fields.sizeKeep)
		} else {
			effects = append(effects, "A disk can grow while it is used.")
		}
	}
	if len(changes) == 0 {
		return nil, nil, refuse(http.StatusConflict, "There is no difference any more. Compare again.")
	}
	return changes, effects, nil
}

func terraformWork(userID int, ask codeAsk) (codeWork, error) {
	live, err := loadCloudRow(userID, ask.Resource)
	if err != nil {
		return codeWork{}, err
	}
	changes, _, err := terraformChanges(ask.Address, ask.Type, ask.SizeGB, live)
	if err != nil {
		return codeWork{}, err
	}
	words := []string{}
	for _, c := range changes {
		words = append(words, c.Key+" from "+c.From+" to "+c.To)
	}
	name := ask.Address
	if _, after, ok := strings.Cut(name, "."); ok {
		name = after
	}
	return codeWork{Source: helperTerraform, SourceID: live.ResourceID, ProjectID: live.Project, Environment: live.Environment, Choice: "keep_cloud",
		Title:  ask.Address + ": keep the version of the cloud",
		Reason: "The cloud and the Terraform code differ. This writes the value of the cloud into the code: " + strings.Join(words, ", ") + ". Run a plan before you merge it. It should show no change for this resource.",
		Link:   "/service-map", Hints: []string{name, live.Environment},
		Edit: oneFile(func(content string) (string, error) { return changeTerraformValues(content, ask.Address, changes) })}, nil
}

var terraformNamePattern = regexp.MustCompile(`[^a-z0-9_]+`)

// importBlock drafts the text that takes a resource into Terraform.
func importBlock(live cloudRow) string {
	kind, id := terraformImports[live.Kind], live.ResourceID
	if kind == "" {
		return ""
	}
	if live.Kind == "database" { // Terraform wants the short name of a database, not its full address.
		id = id[strings.LastIndex(id, ":")+1:]
	}
	name := strings.Trim(terraformNamePattern.ReplaceAllString(strings.ToLower(firstNonEmpty(live.Name, "imported")), "_"), "_")
	if name == "" || name[0] >= '0' && name[0] <= '9' {
		name = "imported_" + name
	}
	if !codeValuePattern.MatchString(id) {
		return ""
	}
	return fmt.Sprintf("import {\n  to = %s.%s\n  id = %q\n}\n", kind, name, id)
}

type knownChange struct {
	Number string    `json:"number"`
	Title  string    `json:"title"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
	Link   string    `json:"link"`
}

// findKnownChanges looks for approved changes that name this resource. It is a hint, not a proof.
func findKnownChanges(live cloudRow) ([]knownChange, error) {
	short := live.ResourceID[strings.LastIndexAny(live.ResourceID, ":/")+1:]
	out := []knownChange{}
	if len(short) < 6 {
		return out, nil
	}
	err := eachRow(`SELECT id, COALESCE(change_number, ''), title, COALESCE(author, ''), created_at FROM change_requests WHERE project_id = $1 AND created_at > $2 AND (LOWER(COALESCE(cab_status, '')) = 'approved' OR cab_approved_at IS NOT NULL)
		AND (POSITION(LOWER($3) IN LOWER(title)) > 0 OR POSITION(LOWER($3) IN LOWER(COALESCE(summary, ''))) > 0) ORDER BY id DESC LIMIT 3`, []any{live.Project, time.Now().AddDate(0, -6, 0), short}, func(scan func(...any) error) error {
		c, id := knownChange{}, 0
		if err := scan(&id, &c.Number, &c.Title, &c.By, &c.At); err != nil {
			return err
		}
		if strings.Contains(c.By, "@") {
			c.By = ""
		}
		c.Number, c.Link = firstNonEmpty(c.Number, formatChangeNumber(id)), fmt.Sprintf("/changes/%d", id)
		out = append(out, c)
		return nil
	})
	return out, err
}

// serveTerraformHelp explains both ways for one difference.
func serveTerraformHelp(w http.ResponseWriter, r *http.Request, userID int) {
	var ask terraformAsk
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&ask) != nil {
		writeAPIError(w, r, http.StatusBadRequest, "The resource could not be read.", nil)
		return
	}
	live, err := loadCloudRow(userID, ask.Resource)
	if err != nil {
		writeRefusal(w, r, err, "The resource could not be loaded.")
		return
	}
	known, err := findKnownChanges(live)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The changes could not be loaded.", err)
		return
	}
	answer := map[string]any{"status": "ok", "known_changes": known, "project_id": live.Project, "record": live.ResourceID}
	if ask.Address == "" {
		answer["import"] = importBlock(live)
		_ = writeJSONResponse(w, http.StatusOK, answer)
		return
	}
	changes, effects, err := terraformChanges(ask.Address, ask.Type, ask.SizeGB, live)
	if err != nil {
		writeRefusal(w, r, err, "The difference could not be checked.")
		return
	}
	lost := slices.ContainsFunc(effects, func(e string) bool { return strings.Contains(e, "lost") })
	steps := []string{"Ask the person who made the change whether it is still needed.", "Run terraform plan, and check that only " + ask.Address + " changes.", "Read in the plan whether it is changed in place or replaced.", "Apply it at a quiet time, the way your team always does."}
	if lost {
		steps = []string{"Don't apply the old size. Keep the version of the cloud, or make a new smaller disk and copy the data by hand."}
	}
	effect := strings.Join(effects, " ")
	answer["changes"], answer["effect"], answer["steps"], answer["danger"] = changes, firstNonEmpty(effect, terraformEffectUnknown), steps, lost
	_ = writeJSONResponse(w, http.StatusOK, answer)
}
