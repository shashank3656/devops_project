package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"
)

// Azure and Google Cloud are read with a key that may only read. The key is a server secret, never a saved value.
// The addresses are fixed, so nothing in a key or an answer can send the server somewhere else.

var (
	azureSignIn    = "https://login.microsoftonline.com"
	azureAPI       = "https://management.azure.com"
	googleSignIn   = "https://oauth2.googleapis.com/token"
	googleAssetAPI = "https://cloudasset.googleapis.com"
)

const cloudMostPages = 40

var errNoFederatedRead = errors.New("reading needs a key with read-only rights. Set the account to use a server secret")

// cloudJSON sends one request and reads its JSON answer. Errors never repeat what the other side said.
func cloudJSON(ctx context.Context, client *http.Client, method, address string, body []byte, contentType string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return errors.New("the address is not valid")
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := client.Do(req)
	if err != nil {
		var refused *oauth2.RetrieveError
		if errors.As(err, &refused) {
			return errors.New("the key was refused")
		}
		return errors.New("the cloud did not answer")
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return errors.New("the key has no right to read this")
	case res.StatusCode == http.StatusTooManyRequests:
		return errors.New("the cloud asked us to wait. Try again later")
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("the cloud answered with code %d", res.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 30<<20)).Decode(out) != nil {
		return errors.New("the answer could not be read")
	}
	return nil
}

func azureClient(ctx context.Context, creds *cloudAccountCredentials) (*http.Client, error) {
	if creds == nil || creds.AuthMode != "static_ref" {
		return nil, errNoFederatedRead
	}
	raw, err := resolveSecretRef(creds.SecretRef)
	if err != nil {
		return nil, err
	}
	var key struct {
		Tenant string `json:"tenant_id"`
		Client string `json:"client_id"`
		Secret string `json:"client_secret"`
	}
	if json.Unmarshal([]byte(raw), &key) != nil || !azureTenantID.MatchString(key.Tenant) || key.Client == "" || key.Secret == "" {
		return nil, errors.New("the server secret must be JSON with tenant_id, client_id and client_secret")
	}
	var answer struct {
		Token string `json:"access_token"`
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {key.Client}, "client_secret": {key.Secret}, "scope": {"https://management.azure.com/.default"}}
	if err := cloudJSON(ctx, awsReadClient, http.MethodPost, azureSignIn+"/"+key.Tenant+"/oauth2/v2.0/token", []byte(form.Encode()), "application/x-www-form-urlencoded", &answer); err != nil || answer.Token == "" {
		return nil, errors.New("Azure refused the key")
	}
	client := oauth2.NewClient(context.WithValue(ctx, oauth2.HTTPClient, awsReadClient), oauth2.StaticTokenSource(&oauth2.Token{AccessToken: answer.Token}))
	client.Timeout = 60 * time.Second
	return client, nil
}

// googleClient also gives the billing table, which the owner may add to the key as "billing_table".
func googleClient(ctx context.Context, creds *cloudAccountCredentials) (*http.Client, string, error) {
	if creds == nil || creds.AuthMode != "static_ref" {
		return nil, "", errNoFederatedRead
	}
	raw, err := resolveSecretRef(creds.SecretRef)
	if err != nil {
		return nil, "", err
	}
	var key struct {
		Email   string `json:"client_email"`
		Private string `json:"private_key"`
		ID      string `json:"private_key_id"`
		Bill    string `json:"billing_table"`
	}
	if json.Unmarshal([]byte(raw), &key) != nil || key.Email == "" || key.Private == "" {
		return nil, "", errors.New("the server secret must be the JSON key file of a service account")
	}
	config := jwt.Config{Email: key.Email, PrivateKey: []byte(key.Private), PrivateKeyID: key.ID, Scopes: []string{"https://www.googleapis.com/auth/cloud-platform.read-only"}, TokenURL: googleSignIn}
	client := config.Client(context.WithValue(ctx, oauth2.HTTPClient, awsReadClient))
	client.Timeout = 60 * time.Second
	return client, strings.TrimSpace(key.Bill), nil
}

// kindOfResource gives the same names as AWS, so every page shows all clouds the same way.
func kindOfResource(kind string) string {
	switch strings.ToLower(kind) {
	case "microsoft.compute/virtualmachines", "microsoft.compute/virtualmachinescalesets", "compute.googleapis.com/instance":
		return "server"
	case "microsoft.compute/disks", "compute.googleapis.com/disk", "compute.googleapis.com/regiondisk":
		return "disk"
	case "microsoft.compute/snapshots", "compute.googleapis.com/snapshot":
		return "snapshot"
	case "microsoft.sql/servers/databases", "microsoft.dbforpostgresql/flexibleservers", "microsoft.dbformysql/flexibleservers", "microsoft.documentdb/databaseaccounts", "microsoft.cache/redis", "sqladmin.googleapis.com/instance", "spanner.googleapis.com/instance":
		return "database"
	case "microsoft.network/loadbalancers", "microsoft.network/applicationgateways", "compute.googleapis.com/forwardingrule", "compute.googleapis.com/globalforwardingrule":
		return "load balancer"
	case "microsoft.network/publicipaddresses", "compute.googleapis.com/address", "compute.googleapis.com/globaladdress":
		return "address"
	case "microsoft.network/natgateways":
		return "nat"
	case "microsoft.containerservice/managedclusters", "container.googleapis.com/cluster":
		return "cluster"
	case "microsoft.storage/storageaccounts", "storage.googleapis.com/bucket":
		return "bucket"
	case "microsoft.web/sites", "microsoft.app/containerapps", "run.googleapis.com/service", "cloudfunctions.googleapis.com/function", "cloudfunctions.googleapis.com/cloudfunction":
		return "app"
	}
	return ""
}

func readAzure(ctx context.Context, client *http.Client, subscription string) (cloudFacts, error) {
	facts := cloudFacts{Cloud: "azure", Account: subscription, Currency: "USD"}
	if !azureSubscriptionID.MatchString(subscription) {
		return facts, errors.New("the subscription ID is not valid")
	}
	base := azureAPI + "/subscriptions/" + subscription
	next := base + "/resources?api-version=2021-04-01&$top=500"
	for page := 0; next != ""; page++ {
		if page == cloudMostPages {
			facts.Problems = append(facts.Problems, "Only the first resources were read, because there are very many.")
			break
		}
		var out struct {
			Value []struct {
				ID       string            `json:"id"`
				Name     string            `json:"name"`
				Type     string            `json:"type"`
				Location string            `json:"location"`
				Tags     map[string]string `json:"tags"`
				Managed  string            `json:"managedBy"`
			} `json:"value"`
			Next string `json:"nextLink"`
		}
		if err := cloudJSON(ctx, client, http.MethodGet, next, nil, "", &out); err != nil {
			if page == 0 {
				return facts, errors.New("The resources could not be read: " + err.Error())
			}
			facts.Problems = append(facts.Problems, "Some resources could not be read: "+err.Error()+".")
			break
		}
		for _, item := range out.Value {
			kind := kindOfResource(item.Type)
			if kind == "" {
				continue
			}
			one := cloudPlainResource{ID: item.ID, Name: item.Name, Kind: kind, Region: item.Location, Tags: item.Tags}
			if one.Tags == nil {
				one.Tags = map[string]string{}
			}
			facts.Others = append(facts.Others, one)
			facts.Regions = addOnce(facts.Regions, item.Location, 200)
		}
		if next = out.Next; next != "" && !strings.HasPrefix(next, azureAPI+"/") {
			facts.Problems = append(facts.Problems, "The rest of the list was at an unknown address, so it was not read.")
			break
		}
	}
	facts.Regions = addOnce(facts.Regions, "global", 200) // An empty subscription was still read.
	readAzureUse(ctx, client, base, &facts)
	bill, currency, err := readAzureBill(ctx, client, base)
	if err != nil {
		facts.Problems = append(facts.Problems, "The bill could not be read: "+err.Error()+".")
		return facts, nil
	}
	facts.Bill, facts.Currency = bill, firstNonEmpty(currency, facts.Currency)
	return facts, nil
}

var billDate = regexp.MustCompile(`^\d{8}$`)

func readAzureBill(ctx context.Context, client *http.Client, base string) ([]billDay, string, error) {
	now := time.Now().UTC()
	ask, err := json.Marshal(map[string]any{
		"type": "ActualCost", "timeframe": "Custom",
		"timePeriod": map[string]string{"from": now.AddDate(0, 0, -cloudBillDays).Format(time.DateOnly) + "T00:00:00Z", "to": now.Format(time.DateOnly) + "T00:00:00Z"},
		"dataset":    map[string]any{"granularity": "Daily", "aggregation": map[string]any{"totalCost": map[string]string{"name": "Cost", "function": "Sum"}}, "grouping": []map[string]string{{"type": "Dimension", "name": "ServiceName"}}},
	})
	if err != nil {
		return nil, "", err
	}
	days, currency := []billDay{}, ""
	next := base + "/providers/Microsoft.CostManagement/query?api-version=2023-03-01"
	for page := 0; next != ""; page++ {
		if page == cloudMostPages {
			return nil, "", errors.New("it is too long")
		}
		var out struct {
			Properties struct {
				Next    string `json:"nextLink"`
				Columns []struct {
					Name string `json:"name"`
				} `json:"columns"`
				Rows [][]any `json:"rows"`
			} `json:"properties"`
		}
		if err := cloudJSON(ctx, client, http.MethodPost, next, ask, "application/json", &out); err != nil {
			return nil, "", err
		}
		at := map[string]int{}
		for i, column := range out.Properties.Columns {
			at[column.Name] = i
		}
		for _, name := range []string{"Cost", "UsageDate", "ServiceName", "Currency"} {
			if _, ok := at[name]; !ok {
				return nil, "", errors.New("the answer had no column " + name)
			}
		}
		for _, row := range out.Properties.Rows {
			if len(row) != len(out.Properties.Columns) {
				return nil, "", errors.New("a line was not complete")
			}
			amount, ok := row[at["Cost"]].(float64)
			number, isNumber := row[at["UsageDate"]].(float64)
			day := fmt.Sprintf("%.0f", number)
			money := fmt.Sprint(row[at["Currency"]])
			if !ok || !isNumber || !billDate.MatchString(day) || (currency != "" && money != currency) {
				return nil, "", errors.New("a line could not be read")
			}
			currency = money
			days = append(days, billDay{Day: day[:4] + "-" + day[4:6] + "-" + day[6:], Service: fmt.Sprint(row[at["ServiceName"]]), Amount: amount})
		}
		if next = out.Properties.Next; next != "" && !strings.HasPrefix(next, azureAPI+"/") {
			return nil, "", errors.New("the rest was at an unknown address")
		}
	}
	return days, currency, nil
}

// readGoogle reads the resources, and the bill when the owner exports it to BigQuery.
func readGoogle(ctx context.Context, client *http.Client, project, table string) (cloudFacts, error) {
	facts := cloudFacts{Cloud: "gcp", Account: project, Currency: "USD"}
	if !gcpProjectID.MatchString(project) {
		return facts, errors.New("the project ID is not valid")
	}
	token := ""
	for page := 0; ; page++ {
		if page == cloudMostPages {
			facts.Problems = append(facts.Problems, "Only the first resources were read, because there are very many.")
			break
		}
		var out struct {
			Results []struct {
				Name     string            `json:"name"`
				Type     string            `json:"assetType"`
				Display  string            `json:"displayName"`
				Location string            `json:"location"`
				State    string            `json:"state"`
				Labels   map[string]string `json:"labels"`
			} `json:"results"`
			Next string `json:"nextPageToken"`
		}
		address := googleAssetAPI + "/v1/projects/" + project + ":searchAllResources?pageSize=500&pageToken=" + url.QueryEscape(token)
		if err := cloudJSON(ctx, client, http.MethodGet, address, nil, "", &out); err != nil {
			if page == 0 {
				return facts, errors.New("The resources could not be read: " + err.Error())
			}
			facts.Problems = append(facts.Problems, "Some resources could not be read: "+err.Error()+".")
			break
		}
		for _, item := range out.Results {
			kind := kindOfResource(item.Type)
			if kind == "" {
				continue
			}
			one := cloudPlainResource{ID: item.Name, Name: firstNonEmpty(item.Display, path.Base(item.Name)), Kind: kind, Region: item.Location, State: strings.ToLower(item.State), Tags: item.Labels}
			if one.Tags == nil {
				one.Tags = map[string]string{}
			}
			facts.Others = append(facts.Others, one)
			facts.Regions = addOnce(facts.Regions, item.Location, 200)
		}
		if token = out.Next; token == "" {
			break
		}
	}
	facts.Regions = addOnce(facts.Regions, "global", 200)
	readGoogleUse(ctx, client, project, &facts)
	if table == "" {
		return facts, nil
	}
	bill, currency, err := readGoogleBill(ctx, client, project, table)
	if err != nil {
		facts.Problems = append(facts.Problems, "The bill could not be read: "+err.Error()+".")
		return facts, nil
	}
	facts.Bill, facts.Currency = bill, firstNonEmpty(currency, facts.Currency)
	return facts, nil
}

// testOtherCloud signs in and asks for one page, so "Connected" means that reading works.
func testOtherCloud(provider, account string, creds *cloudAccountCredentials) error {
	if awsValidateOnlyMode() {
		_, err := resolveSecretRef(creds.SecretRef)
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if provider == "azure" {
		client, err := azureClient(ctx, creds)
		if err != nil {
			return err
		}
		var out map[string]any
		return cloudJSON(ctx, client, http.MethodGet, azureAPI+"/subscriptions/"+account+"/resources?api-version=2021-04-01&$top=1", nil, "", &out)
	}
	client, _, err := googleClient(ctx, creds)
	if err != nil {
		return err
	}
	var out map[string]any
	return cloudJSON(ctx, client, http.MethodGet, googleAssetAPI+"/v1/projects/"+account+":searchAllResources?pageSize=1", nil, "", &out)
}

var readableClouds = []string{"aws", "azure", "gcp"}

func cloudCanBeRead(provider string) bool {
	return slices.Contains(readableClouds, normalizeCloudProvider(provider))
}
