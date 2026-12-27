package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Savings for Azure and Google Cloud, and the bill of Google Cloud. Everything here only reads.

var (
	googleComputeAPI  = "https://compute.googleapis.com"
	googleQueryAPI    = "https://bigquery.googleapis.com"
	googleBillPattern = regexp.MustCompile(`^([a-z][a-z0-9-]{4,28}[a-z0-9])\.([A-Za-z0-9_]{1,300})\.(gcp_billing_export[A-Za-z0-9_]{1,200})$`)
	commandWord       = regexp.MustCompile(`^[A-Za-z0-9._/()-]{1,400}$`)
)

const (
	googleBillMostBytes = 20 << 30 // Google asks for money by the size of what a question reads.
	unusedAfter         = 7 * 24 * time.Hour
)

// mark notes what is known about a resource that was already listed.
func mark(facts *cloudFacts, id string, change func(*cloudPlainResource)) {
	for i := range facts.Others {
		if strings.EqualFold(facts.Others[i].ID, id) {
			change(&facts.Others[i])
		}
	}
}

// readAzurePages follows a list to its end, but never to another address.
func readAzurePages[T any](ctx context.Context, client *http.Client, address string, take func(T)) error {
	for page := 0; address != ""; page++ {
		if page == cloudMostPages {
			return errors.New("the list is too long")
		}
		var out struct {
			Value []T    `json:"value"`
			Next  string `json:"nextLink"`
		}
		if err := cloudJSON(ctx, client, http.MethodGet, address, nil, "", &out); err != nil {
			return err
		}
		for _, one := range out.Value {
			take(one)
		}
		if address = out.Next; address != "" && !strings.HasPrefix(address, azureAPI+"/") {
			return errors.New("the rest was at an unknown address")
		}
	}
	return nil
}

// readAzureUse finds disks and addresses that nothing uses, and servers that are off but still paid for.
func readAzureUse(ctx context.Context, client *http.Client, base string, facts *cloudFacts) {
	missed := func(what string, err error) {
		if err != nil {
			facts.Problems = append(facts.Problems, what+" could not be checked for savings: "+err.Error()+".")
		}
	}
	type disk struct {
		ID         string `json:"id"`
		Properties struct {
			State string    `json:"diskState"`
			Size  int       `json:"diskSizeGB"`
			Made  time.Time `json:"timeCreated"`
			Left  time.Time `json:"lastOwnershipUpdateTime"`
		} `json:"properties"`
	}
	missed("Disks", readAzurePages(ctx, client, base+"/providers/Microsoft.Compute/disks?api-version=2023-04-02", func(d disk) {
		mark(facts, d.ID, func(r *cloudPlainResource) {
			idle := d.Properties.State == "Unattached"
			r.Idle, r.DiskGB, r.Since, r.State = &idle, d.Properties.Size, laterOf(d.Properties.Made, d.Properties.Left), map[bool]string{true: "unused", false: "in use"}[idle]
		})
	}))
	type address struct {
		ID         string `json:"id"`
		Properties struct {
			Used any `json:"ipConfiguration"`
			Nat  any `json:"natGateway"`
		} `json:"properties"`
	}
	missed("Addresses", readAzurePages(ctx, client, base+"/providers/Microsoft.Network/publicIPAddresses?api-version=2023-09-01", func(a address) {
		mark(facts, a.ID, func(r *cloudPlainResource) {
			idle := a.Properties.Used == nil && a.Properties.Nat == nil
			r.Idle, r.State = &idle, map[bool]string{true: "unused", false: "in use"}[idle]
		})
	}))
	type server struct {
		ID         string `json:"id"`
		Properties struct {
			View struct {
				Statuses []struct {
					Code string    `json:"code"`
					Time time.Time `json:"time"`
				} `json:"statuses"`
			} `json:"instanceView"`
		} `json:"properties"`
	}
	missed("Servers", readAzurePages(ctx, client, base+"/providers/Microsoft.Compute/virtualMachines?api-version=2023-09-01&statusOnly=true", func(s server) {
		for _, status := range s.Properties.View.Statuses {
			state, ok := strings.CutPrefix(status.Code, "PowerState/")
			if !ok {
				continue
			}
			mark(facts, s.ID, func(r *cloudPlainResource) {
				idle := state == "stopped" // "deallocated" costs nothing, "stopped" costs the same as running.
				r.Idle, r.State = &idle, state
			})
		}
	}))
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// readGoogleUse finds disks and outside addresses that nothing uses.
func readGoogleUse(ctx context.Context, client *http.Client, project string, facts *cloudFacts) {
	type item struct {
		Link   string    `json:"selfLink"`
		Users  []string  `json:"users"`
		Size   string    `json:"sizeGb"`
		Made   time.Time `json:"creationTimestamp"`
		Left   time.Time `json:"lastDetachTimestamp"`
		Status string    `json:"status"`
		Type   string    `json:"addressType"`
	}
	list := func(kind string, take func(item)) {
		token := ""
		for page := 0; page < cloudMostPages; page++ {
			var out struct {
				Items map[string]map[string]json.RawMessage `json:"items"`
				Next  string                                `json:"nextPageToken"`
			}
			err := cloudJSON(ctx, client, http.MethodGet, googleComputeAPI+"/compute/v1/projects/"+project+"/aggregated/"+kind+"?maxResults=500&pageToken="+url.QueryEscape(token), nil, "", &out)
			if err != nil {
				facts.Problems = append(facts.Problems, strings.ToUpper(kind[:1])+kind[1:]+" could not be checked for savings: "+err.Error()+".")
				return
			}
			for _, zone := range out.Items {
				items := []item{}
				if zone[kind] == nil || json.Unmarshal(zone[kind], &items) != nil {
					continue
				}
				for _, one := range items {
					take(one)
				}
			}
			if token = out.Next; token == "" {
				return
			}
		}
	}
	// The list of all resources names a disk //compute.googleapis.com/projects/…, and this one https://…/compute/v1/projects/….
	id := func(link string) string {
		_, after, _ := strings.Cut(link, "/projects/")
		return "//compute.googleapis.com/projects/" + after
	}
	list("disks", func(d item) {
		size, _ := strconv.Atoi(d.Size)
		mark(facts, id(d.Link), func(r *cloudPlainResource) {
			idle := len(d.Users) == 0
			r.Idle, r.DiskGB, r.Since, r.State = &idle, size, laterOf(d.Made, d.Left), map[bool]string{true: "unused", false: "in use"}[idle]
		})
	})
	list("addresses", func(a item) {
		mark(facts, id(a.Link), func(r *cloudPlainResource) {
			idle := a.Status == "RESERVED" && a.Type == "EXTERNAL"
			r.Idle = &idle
		})
	})
}

// otherCloudSavings uses the same kinds as AWS, so the pages show them the same way.
func otherCloudSavings(f cloudFacts, now time.Time) []foundSaving {
	out := []foundSaving{}
	for _, o := range f.Others {
		if o.Idle == nil || !*o.Idle || !commandWord.MatchString(o.ID) || !commandWord.MatchString(o.Name) {
			continue
		}
		s := foundSaving{Resource: o.ID, Name: o.Name, Region: o.Region, Environment: environmentOf(o.Tags), Owner: ownerOf(o.Tags), Risk: "medium", Counted: unknownPrice}
		switch o.Kind {
		case "disk":
			if o.Since.IsZero() || now.Sub(o.Since) < unusedAfter {
				continue
			}
			s.Kind, s.Title, s.Why = "unused disk", "Remove a disk that no server uses", fmt.Sprintf("This %d GB disk is not attached to a server.", o.DiskGB)
			s.Steps, s.Undo = "Ask the owner. Make a snapshot, check that it finished, then delete the disk.", "Make a new disk from the snapshot."
			if f.Cloud == "azure" {
				s.Code = fmt.Sprintf("az snapshot create --resource-group %s --name before-removal-%s --source %s\n# Check that the snapshot is ready, then:\naz disk delete --ids %s", azureGroup(o.ID), o.Name, o.ID, o.ID)
			} else {
				s.Code = fmt.Sprintf("gcloud compute snapshots create before-removal-%[1]s --source-disk %[1]s %[2]s\n# Check that the snapshot is ready, then:\ngcloud compute disks delete %[1]s %[2]s", o.Name, googlePlace(o))
			}
		case "address":
			s.Kind, s.Title, s.Why = "unused address", "Give back a fixed address nobody uses", "This address is not connected to anything."
			s.Steps, s.Undo = "Check that no DNS name or allow list uses it. Then give it back.", "You can ask for a new address, but not for the same one."
			if f.Cloud == "azure" {
				s.Code = "az network public-ip delete --ids " + o.ID
			} else {
				s.Code = fmt.Sprintf("gcloud compute addresses delete %s %s", o.Name, googlePlace(o))
			}
		case "server":
			s.Kind, s.Title, s.Why = "stopped server", "Free a server that is off but still paid for", "It is stopped, but Azure still holds it for you and asks for the full price."
			s.Steps, s.Undo, s.Risk = "Ask the owner. Then stop it with \"deallocate\", so that Azure asks only for its disks.", "Start the server again. Its address can change.", "low"
			s.Code = "az vm deallocate --ids " + o.ID
		default:
			continue
		}
		out = append(out, s)
	}
	return out
}

func azureGroup(id string) string {
	parts := strings.Split(id, "/")
	for i := range parts[:len(parts)-1] {
		if strings.EqualFold(parts[i], "resourceGroups") {
			return parts[i+1]
		}
	}
	return "<resource group>"
}

func googlePlace(o cloudPlainResource) string {
	switch {
	case strings.Contains(o.ID, "/zones/"):
		return "--zone " + path.Base(o.Region)
	case strings.Contains(o.ID, "/regions/"):
		return "--region " + path.Base(o.Region)
	}
	return "--global"
}

// ---- the bill of Google Cloud ----

// readGoogleBill reads the export of the bill. Google writes the bill only to a BigQuery table that the owner chooses.
func readGoogleBill(ctx context.Context, client *http.Client, project, table string) ([]billDay, string, error) {
	m := googleBillPattern.FindStringSubmatch(table)
	if m == nil {
		return nil, "", errors.New("billing_table must look like project.dataset.gcp_billing_export_v1_…")
	}
	since := time.Now().UTC().AddDate(0, 0, -cloudBillDays).Format(time.DateOnly)
	parameter := func(name, value string) map[string]any {
		return map[string]any{"name": name, "parameterType": map[string]string{"type": "STRING"}, "parameterValue": map[string]string{"value": value}}
	}
	ask, err := json.Marshal(map[string]any{
		"useLegacySql": false, "timeoutMs": 45000, "maxResults": 10000, "maximumBytesBilled": strconv.Itoa(googleBillMostBytes), "parameterMode": "NAMED",
		"queryParameters": []any{parameter("project", project), parameter("since", since)},
		"query": "SELECT FORMAT_DATE('%Y-%m-%d', DATE(usage_start_time)), service.description, sku.description, currency, SUM(cost) + SUM(IFNULL((SELECT SUM(c.amount) FROM UNNEST(credits) AS c), 0)), SUM(IFNULL(usage.amount_in_pricing_units, 0)) FROM `" + table +
			"` WHERE project.id = @project AND _PARTITIONTIME >= TIMESTAMP(@since) AND usage_start_time >= TIMESTAMP(@since) GROUP BY 1, 2, 3, 4",
	})
	if err != nil {
		return nil, "", err
	}
	type answer struct {
		Done bool `json:"jobComplete"`
		Job  struct {
			ID       string `json:"jobId"`
			Location string `json:"location"`
		} `json:"jobReference"`
		Rows []struct {
			F []struct {
				V *string `json:"v"`
			} `json:"f"`
		} `json:"rows"`
		Next string `json:"pageToken"`
	}
	base := googleQueryAPI + "/bigquery/v2/projects/" + m[1] + "/queries"
	out := answer{}
	if err := cloudJSON(ctx, client, http.MethodPost, base, ask, "application/json", &out); err != nil {
		return nil, "", err
	}
	days, currency, job := []billDay{}, "", out.Job
	for page := 0; ; page++ {
		if !out.Done {
			return nil, "", errors.New("the question took too long")
		}
		for _, row := range out.Rows {
			if len(row.F) != 6 || slices.ContainsFunc(row.F, func(f struct {
				V *string `json:"v"`
			}) bool {
				return f.V == nil
			}) {
				return nil, "", errors.New("a line was not complete")
			}
			amount, a := strconv.ParseFloat(*row.F[4].V, 64)
			quantity, b := strconv.ParseFloat(*row.F[5].V, 64)
			if a != nil || b != nil || currency != "" && currency != *row.F[3].V {
				return nil, "", errors.New("a line could not be read")
			}
			currency = *row.F[3].V
			days = append(days, billDay{Day: *row.F[0].V, Service: *row.F[1].V, Usage: *row.F[2].V, Amount: amount, Quantity: quantity})
		}
		if out.Next == "" {
			return days, currency, nil
		}
		if page == cloudMostPages {
			return nil, "", errors.New("it is too long")
		}
		next := base + "/" + url.PathEscape(job.ID) + "?maxResults=10000&location=" + url.QueryEscape(job.Location) + "&pageToken=" + url.QueryEscape(out.Next)
		out = answer{}
		if err := cloudJSON(ctx, client, http.MethodGet, next, nil, "", &out); err != nil {
			return nil, "", err
		}
	}
}
