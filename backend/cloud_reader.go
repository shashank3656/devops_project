package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	ec2types "github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

// The cloud reader looks at one AWS account: the daily bill, the list of resources and how busy they are. It only
// uses calls that read. Every resource goes on the shared map, and the savings finder works on the same facts.

type cloudInstance struct {
	Network                 string
	Reach                   *cloudReach // nil means that it is not known
	ID, Type, Region, State string
	Started, Stopped        time.Time
	Disks                   []string
	Tags                    map[string]string
	AverageCPU, HighestCPU  *float64 // empty means unknown
}

type cloudVolume struct {
	ID, Type, Region string
	SizeGB           int
	Instance         string
	Created          time.Time
	Tags             map[string]string
}

type cloudSnapshot struct {
	ID, Volume, Region string
	SizeGB             int
	Started            time.Time
	UsedByImage        bool
	Tags               map[string]string
}

type cloudPlainResource struct {
	Network                       string
	Reach                         *cloudReach // nil means that it is not known
	UsedGB, SizeGB                float64     // 0 when it is not known
	ID, Name, Kind, Region, State string
	Tags                          map[string]string
	Idle                          *bool // empty means unknown
	DiskGB                        int
	Since                         time.Time // since when it is not used, as far as we know
}

type billDay struct {
	Day              string
	Service, Usage   string
	Amount, Quantity float64
}

type cloudFacts struct {
	Cloud     string // empty means AWS
	Account   string
	Currency  string
	Instances []cloudInstance
	Volumes   []cloudVolume
	Snapshots []cloudSnapshot
	Others    []cloudPlainResource
	Bill      []billDay
	Regions   []string
	Problems  []string // what could not be read
}

const (
	cloudReadLongest   = 20 * time.Minute
	cloudBillDays      = 45
	cloudBillMostPages = 10 // AWS asks 0.01 USD for each page
	cloudMostMetrics   = 200
)

// awsReadConfig signs in with the read-only access of the account.
func awsReadConfig(ctx context.Context, creds *cloudAccountCredentials) (aws.Config, error) {
	if creds == nil {
		return aws.Config{}, errors.New("this account has no access details")
	}
	if creds.AuthMode == "static_ref" {
		raw, err := resolveSecretRef(creds.SecretRef)
		if err != nil {
			return aws.Config{}, err
		}
		return awsConfigFromSecretRef(ctx, raw)
	}
	base, ok := awsBaseConfig(ctx)
	if !ok {
		return aws.Config{}, errors.New("the server has no AWS identity of its own, so it can't use the read-only role")
	}
	input := &sts.AssumeRoleInput{RoleArn: aws.String(creds.RoleARN), RoleSessionName: aws.String("opstrellis-read"), DurationSeconds: aws.Int32(3600)}
	if creds.ExternalID != "" {
		input.ExternalId = aws.String(creds.ExternalID)
	}
	if base.Region == "" {
		base.Region = "us-east-1"
	}
	out, err := sts.NewFromConfig(base).AssumeRole(ctx, input)
	if err != nil || out.Credentials == nil {
		return aws.Config{}, sanitizeAWSTestError(errors.Join(err, errors.New("no credentials")))
	}
	base.Credentials = credentials.NewStaticCredentialsProvider(aws.ToString(out.Credentials.AccessKeyId), aws.ToString(out.Credentials.SecretAccessKey), aws.ToString(out.Credentials.SessionToken))
	return base, nil
}

// readCloudAccount is a variable, so tests need no AWS account.
var readCloudAccount = func(ctx context.Context, accountID int) (cloudFacts, error) {
	account, creds, err := getCloudAccountCredentials(accountID)
	if err != nil || account == nil {
		return cloudFacts{}, errors.New("the access details of this account could not be opened")
	}
	switch account.Provider {
	case "azure":
		client, err := azureClient(ctx, creds)
		if err != nil {
			return cloudFacts{}, err
		}
		return readAzure(ctx, client, account.AccountID)
	case "gcp":
		client, table, err := googleClient(ctx, creds)
		if err != nil {
			return cloudFacts{}, err
		}
		return readGoogle(ctx, client, account.AccountID, table)
	case "aws":
	default:
		return cloudFacts{}, errors.New("this cloud can't be read")
	}
	cfg, err := awsReadConfig(ctx, creds)
	if err != nil {
		return cloudFacts{}, err
	}
	return readAWS(ctx, cfg, account.AccountID)
}

func readAWS(ctx context.Context, cfg aws.Config, wantAccount string) (cloudFacts, error) {
	facts := cloudFacts{Currency: "USD"}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	id, err := awsCallerAccountID(ctx, cfg)
	if err != nil {
		return facts, sanitizeAWSTestError(err)
	}
	if wantAccount != "" && id != wantAccount {
		return facts, errors.New("the access belongs to another AWS account")
	}
	facts.Account = id
	missed := func(what string, err error) {
		log.Printf("[Cloud] %s: %v", what, err)
		facts.Problems = append(facts.Problems, what+" could not be read. "+plainAWSReason(err))
	}
	if facts.Bill, facts.Currency, err = readAWSBill(ctx, cfg); err != nil {
		missed("The bill", err)
	}
	regions, err := ec2.NewFromConfig(cfg).DescribeRegions(ctx, &ec2.DescribeRegionsInput{})
	if err != nil {
		missed("The list of regions", err)
		return facts, nil
	}
	for _, region := range regions.Regions {
		name := aws.ToString(region.RegionName)
		facts.Regions = append(facts.Regions, name)
		here := cfg.Copy()
		here.Region = name
		readAWSRegion(ctx, here, &facts, missed)
		if ctx.Err() != nil {
			facts.Problems = append(facts.Problems, "The time was over before every region was read.")
			break
		}
	}
	return facts, nil
}

func plainAWSReason(err error) string {
	text := strings.ToLower(fmt.Sprint(err))
	switch {
	case strings.Contains(text, "unauthorized"), strings.Contains(text, "accessdenied"), strings.Contains(text, "not authorized"):
		return "The role has no permission for this."
	case strings.Contains(text, "throttl"), strings.Contains(text, "rate exceeded"):
		return "AWS asked us to slow down."
	default:
		return "AWS did not answer as expected."
	}
}

func awsTags(tags []ec2types.Tag) map[string]string {
	out := map[string]string{}
	for _, tag := range tags {
		out[aws.ToString(tag.Key)] = aws.ToString(tag.Value)
	}
	return out
}

func readAWSRegion(ctx context.Context, cfg aws.Config, facts *cloudFacts, missed func(string, error)) {
	api, region := ec2.NewFromConfig(cfg), cfg.Region
	doors, err := readAWSDoors(ctx, api)
	if err != nil {
		missed("Network rules in "+region, err)
	}
	for pages := ec2.NewDescribeInstancesPaginator(api, &ec2.DescribeInstancesInput{}); pages.HasMorePages(); {
		page, err := pages.NextPage(ctx)
		if err != nil {
			missed("Servers in "+region, err)
			break
		}
		for _, group := range page.Reservations {
			for _, item := range group.Instances {
				if item.State == nil || item.State.Name == ec2types.InstanceStateNameTerminated {
					continue
				}
				one := cloudInstance{ID: aws.ToString(item.InstanceId), Type: string(item.InstanceType), Region: region, State: string(item.State.Name), Started: aws.ToTime(item.LaunchTime), Tags: awsTags(item.Tags)}
				one.Stopped = stoppedAt(aws.ToString(item.StateTransitionReason))
				groups := []string{}
				for _, group := range item.SecurityGroups {
					groups = append(groups, aws.ToString(group.GroupId))
				}
				one.Network, one.Reach = aws.ToString(item.VpcId), reachOf(item.PublicIpAddress != nil, groups, doors)
				for _, disk := range item.BlockDeviceMappings {
					if disk.Ebs != nil {
						one.Disks = append(one.Disks, aws.ToString(disk.Ebs.VolumeId))
					}
				}
				facts.Instances = append(facts.Instances, one)
			}
		}
	}
	for pages := ec2.NewDescribeVolumesPaginator(api, &ec2.DescribeVolumesInput{}); pages.HasMorePages(); {
		page, err := pages.NextPage(ctx)
		if err != nil {
			missed("Disks in "+region, err)
			break
		}
		for _, item := range page.Volumes {
			one := cloudVolume{ID: aws.ToString(item.VolumeId), Type: string(item.VolumeType), Region: region, SizeGB: int(aws.ToInt32(item.Size)), Created: aws.ToTime(item.CreateTime), Tags: awsTags(item.Tags)}
			if len(item.Attachments) > 0 {
				one.Instance = aws.ToString(item.Attachments[0].InstanceId)
			}
			facts.Volumes = append(facts.Volumes, one)
		}
	}
	readAWSSnapshots(ctx, api, region, facts, missed)
	if out, err := api.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{}); err != nil {
		missed("Fixed addresses in "+region, err)
	} else {
		for _, item := range out.Addresses {
			idle := item.AssociationId == nil
			facts.Others = append(facts.Others, cloudPlainResource{ID: aws.ToString(item.AllocationId), Name: aws.ToString(item.PublicIp), Kind: "address", Region: region, State: map[bool]string{true: "unused", false: "in use"}[idle], Tags: awsTags(item.Tags), Idle: &idle})
		}
	}
	if out, err := api.DescribeNatGateways(ctx, &ec2.DescribeNatGatewaysInput{}); err != nil {
		missed("NAT gateways in "+region, err)
	} else {
		for _, item := range out.NatGateways {
			if item.State != ec2types.NatGatewayStateAvailable {
				continue
			}
			one := cloudPlainResource{ID: aws.ToString(item.NatGatewayId), Kind: "nat", Region: region, State: "available", Tags: awsTags(item.Tags)}
			if use, err := awsMetric(ctx, cfg, "AWS/NATGateway", "BytesOutToDestination", "NatGatewayId", one.ID); err == nil && use != nil && time.Since(aws.ToTime(item.CreateTime)) > 14*24*time.Hour {
				idle := use.highest == 0
				one.Idle = &idle
			}
			facts.Others = append(facts.Others, one)
		}
	}
	if items, err := readAWSDatabases(ctx, cfg, doors); err != nil {
		missed("Databases in "+region, err)
	} else {
		facts.Others = append(facts.Others, items...)
	}
	if items, err := readAWSLoadBalancers(ctx, cfg); err != nil {
		missed("Load balancers in "+region, err)
	} else {
		facts.Others = append(facts.Others, items...)
	}
	asked := 0
	for i := range facts.Instances {
		one := &facts.Instances[i]
		if one.Region != region || one.State != "running" || time.Since(one.Started) < 14*24*time.Hour {
			continue
		}
		if asked++; asked > cloudMostMetrics {
			facts.Problems = append(facts.Problems, fmt.Sprintf("Only %d servers in %s were asked how busy they are.", cloudMostMetrics, region))
			break
		}
		use, err := awsMetric(ctx, cfg, "AWS/EC2", "CPUUtilization", "InstanceId", one.ID)
		if err != nil {
			missed("How busy servers are in "+region, err)
			break
		}
		if use != nil {
			one.AverageCPU, one.HighestCPU = &use.average, &use.highest
		}
	}
}

// stoppedAt reads "User initiated (2026-10-02 08:11:00 GMT)".
func stoppedAt(reason string) time.Time {
	_, rest, ok := strings.Cut(reason, "(")
	if !ok {
		return time.Time{}
	}
	at, err := time.Parse("2006-01-02 15:04:05 MST", strings.TrimSuffix(rest, ")"))
	if err != nil {
		return time.Time{}
	}
	return at
}

func readAWSSnapshots(ctx context.Context, api *ec2.Client, region string, facts *cloudFacts, missed func(string, error)) {
	images, err := api.DescribeImages(ctx, &ec2.DescribeImagesInput{Owners: []string{"self"}})
	if err != nil {
		missed("Images in "+region, err)
		return // Without them we can't tell which snapshots are in use.
	}
	used := map[string]bool{}
	for _, image := range images.Images {
		for _, disk := range image.BlockDeviceMappings {
			if disk.Ebs != nil {
				used[aws.ToString(disk.Ebs.SnapshotId)] = true
			}
		}
	}
	for pages := ec2.NewDescribeSnapshotsPaginator(api, &ec2.DescribeSnapshotsInput{OwnerIds: []string{"self"}}); pages.HasMorePages(); {
		page, err := pages.NextPage(ctx)
		if err != nil {
			missed("Snapshots in "+region, err)
			return
		}
		for _, item := range page.Snapshots {
			id := aws.ToString(item.SnapshotId)
			facts.Snapshots = append(facts.Snapshots, cloudSnapshot{ID: id, Volume: aws.ToString(item.VolumeId), Region: region, SizeGB: int(aws.ToInt32(item.VolumeSize)), Started: aws.ToTime(item.StartTime), UsedByImage: used[id], Tags: awsTags(item.Tags)})
		}
	}
}

// ---- calls without their own SDK package ----

var awsReadClient = &http.Client{Timeout: 30 * time.Second}

func awsSignedPost(ctx context.Context, cfg aws.Config, service, region, address, contentType, target string, body []byte) ([]byte, error) {
	creds, err := cfg.Credentials.Retrieve(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	if target != "" {
		req.Header.Set("X-Amz-Target", target)
	}
	if err := v4.NewSigner().SignHTTP(ctx, creds, req, sha256Hex(string(body)), service, region, time.Now()); err != nil {
		return nil, err
	}
	res, err := awsReadClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d: %s", service, res.StatusCode, cutText(string(raw), 300))
	}
	return raw, nil
}

func awsQuery(ctx context.Context, cfg aws.Config, service string, form url.Values, out any) error {
	raw, err := awsSignedPost(ctx, cfg, service, cfg.Region, "https://"+service+"."+cfg.Region+".amazonaws.com/", "application/x-www-form-urlencoded; charset=utf-8", "", []byte(form.Encode()))
	if err != nil {
		return err
	}
	return xml.Unmarshal(raw, out)
}

type awsUse struct{ average, highest float64 }

// awsMetric gives the average and highest value of the last 14 days. Nothing recorded means unknown, not zero.
func awsMetric(ctx context.Context, cfg aws.Config, space, name, dimension, id string) (*awsUse, error) {
	var out struct {
		Points []struct {
			Average float64 `xml:"Average"`
			Maximum float64 `xml:"Maximum"`
		} `xml:"GetMetricStatisticsResult>Datapoints>member"`
	}
	now := time.Now().UTC()
	err := awsQuery(ctx, cfg, "monitoring", url.Values{
		"Action": {"GetMetricStatistics"}, "Version": {"2010-08-01"}, "Namespace": {space}, "MetricName": {name}, "Dimensions.member.1.Name": {dimension}, "Dimensions.member.1.Value": {id},
		"StartTime": {now.AddDate(0, 0, -14).Format(time.RFC3339)}, "EndTime": {now.Format(time.RFC3339)}, "Period": {"3600"}, "Statistics.member.1": {"Average"}, "Statistics.member.2": {"Maximum"},
	}, &out)
	if err != nil || len(out.Points) < 24*10 { // fewer than ten full days say too little
		return nil, err
	}
	use := awsUse{}
	for _, point := range out.Points {
		use.average += point.Average / float64(len(out.Points))
		use.highest = max(use.highest, point.Maximum)
	}
	return &use, nil
}

func readAWSDatabases(ctx context.Context, cfg aws.Config, doors map[string][]string) ([]cloudPlainResource, error) {
	items := []cloudPlainResource{}
	for marker := ""; ; {
		var out struct {
			Marker string `xml:"DescribeDBInstancesResult>Marker"`
			Rows   []struct {
				ID     string   `xml:"DBInstanceIdentifier"`
				ARN    string   `xml:"DBInstanceArn"`
				Class  string   `xml:"DBInstanceClass"`
				Engine string   `xml:"Engine"`
				Status string   `xml:"DBInstanceStatus"`
				Backup int      `xml:"BackupRetentionPeriod"`
				SizeGB int      `xml:"AllocatedStorage"`
				Public bool     `xml:"PubliclyAccessible"`
				VPC    string   `xml:"DBSubnetGroup>VpcId"`
				Groups []string `xml:"VpcSecurityGroups>VpcSecurityGroupMembership>VpcSecurityGroupId"`
				Tags   []struct {
					Key   string `xml:"Key"`
					Value string `xml:"Value"`
				} `xml:"TagList>Tag"`
			} `xml:"DescribeDBInstancesResult>DBInstances>DBInstance"`
		}
		form := url.Values{"Action": {"DescribeDBInstances"}, "Version": {"2014-10-31"}}
		if marker != "" {
			form.Set("Marker", marker)
		}
		if err := awsQuery(ctx, cfg, "rds", form, &out); err != nil {
			return items, err
		}
		for _, row := range out.Rows {
			tags := map[string]string{"opstrellis:type": row.Class + " " + row.Engine, "opstrellis:backup-days": strconv.Itoa(row.Backup)}
			for _, tag := range row.Tags {
				tags[tag.Key] = tag.Value
			}
			one := cloudPlainResource{ID: row.ARN, Name: row.ID, Kind: "database", Region: cfg.Region, State: row.Status, Tags: tags, Network: row.VPC, Reach: reachOf(row.Public, row.Groups, doors)}
			// Aurora grows by itself and reports no free space, so it gets no forecast.
			if row.SizeGB > 1 && !strings.HasPrefix(row.Engine, "aurora") {
				if free, err := awsFreeSpace(ctx, cfg, row.ID); err != nil {
					log.Printf("[Cloud] free space of a database: %v", err)
				} else if free != nil {
					one.SizeGB, one.UsedGB = float64(row.SizeGB), max(0, float64(row.SizeGB)-*free)
				}
			}
			items = append(items, one)
		}
		if marker = out.Marker; marker == "" || len(items) > 5000 {
			return items, nil
		}
	}
}

func readAWSLoadBalancers(ctx context.Context, cfg aws.Config) ([]cloudPlainResource, error) {
	var out struct {
		Rows []struct {
			ARN    string `xml:"LoadBalancerArn"`
			Name   string `xml:"LoadBalancerName"`
			State  string `xml:"State>Code"`
			Scheme string `xml:"Scheme"`
			VPC    string `xml:"VpcId"`
		} `xml:"DescribeLoadBalancersResult>LoadBalancers>member"`
	}
	if err := awsQuery(ctx, cfg, "elasticloadbalancing", url.Values{"Action": {"DescribeLoadBalancers"}, "Version": {"2015-12-01"}}, &out); err != nil {
		return nil, err
	}
	items := []cloudPlainResource{}
	for _, row := range out.Rows {
		items = append(items, cloudPlainResource{ID: row.ARN, Name: row.Name, Kind: "load balancer", Region: cfg.Region, State: row.State, Tags: map[string]string{}, Network: row.VPC, Reach: &cloudReach{Open: row.Scheme == "internet-facing", Ports: []string{}}})
	}
	return items, nil
}

// readAWSBill asks for the daily cost by service and kind of use. The last two days are still changing at AWS.
func readAWSBill(ctx context.Context, cfg aws.Config) ([]billDay, string, error) {
	now, out, currency, next := time.Now().UTC(), []billDay{}, "USD", ""
	for page := 0; ; page++ {
		ask := map[string]any{
			"TimePeriod":  map[string]string{"Start": now.AddDate(0, 0, -cloudBillDays).Format(time.DateOnly), "End": now.Format(time.DateOnly)},
			"Granularity": "DAILY", "Metrics": []string{"UnblendedCost", "UsageQuantity"},
			"GroupBy": []map[string]string{{"Type": "DIMENSION", "Key": "SERVICE"}, {"Type": "DIMENSION", "Key": "USAGE_TYPE"}},
		}
		if next != "" {
			ask["NextPageToken"] = next
		}
		body, err := json.Marshal(ask)
		if err != nil {
			return out, currency, err
		}
		raw, err := awsSignedPost(ctx, cfg, "ce", "us-east-1", "https://ce.us-east-1.amazonaws.com/", "application/x-amz-json-1.1", "AWSInsightsIndexService.GetCostAndUsage", body)
		if err != nil {
			return out, currency, err
		}
		days, token, unit, err := parseAWSBill(raw)
		if err != nil {
			return out, currency, err
		}
		out, next, currency = append(out, days...), token, firstNonEmpty(unit, currency)
		if next == "" {
			return out, currency, nil
		}
		if page+1 >= cloudBillMostPages {
			return nil, currency, errors.New("the bill has more parts than we read in one go")
		}
	}
}

func parseAWSBill(raw []byte) ([]billDay, string, string, error) {
	var answer struct {
		Next string `json:"NextPageToken"`
		Days []struct {
			Period struct {
				Start string `json:"Start"`
			} `json:"TimePeriod"`
			Groups []struct {
				Keys    []string `json:"Keys"`
				Metrics map[string]struct {
					Amount string `json:"Amount"`
					Unit   string `json:"Unit"`
				} `json:"Metrics"`
			} `json:"Groups"`
		} `json:"ResultsByTime"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, "", "", err
	}
	out, unit := []billDay{}, ""
	for _, day := range answer.Days {
		for _, group := range day.Groups {
			amount, err := strconv.ParseFloat(group.Metrics["UnblendedCost"].Amount, 64)
			if err != nil || len(group.Keys) != 2 {
				return nil, "", "", errors.New("a line of the bill could not be read")
			}
			quantity, _ := strconv.ParseFloat(group.Metrics["UsageQuantity"].Amount, 64)
			unit = group.Metrics["UnblendedCost"].Unit
			out = append(out, billDay{Day: day.Period.Start, Service: group.Keys[0], Usage: group.Keys[1], Amount: amount, Quantity: quantity})
		}
	}
	return out, answer.Next, unit, nil
}

// ---- runs ----

func startCloudReader() {
	go func() {
		for !apiStopping.Load() {
			readNextCloudAccount()
			time.Sleep(20 * time.Second)
		}
	}()
}

// readNextCloudAccount queues daily reads and does one waiting read.
func readNextCloudAccount() {
	saveOrLog("The daily cloud reads", `INSERT INTO cloud_reads (cloud_account_id, created_by) SELECT s.cloud_account_id, s.updated_by FROM cloud_read_settings s
		JOIN cloud_accounts a ON a.id = s.cloud_account_id AND a.status <> 'disabled'
		WHERE s.daily AND NOT EXISTS (SELECT 1 FROM cloud_reads r WHERE r.cloud_account_id = s.cloud_account_id AND r.created_at > CURRENT_TIMESTAMP - INTERVAL '23 hours')
		ON CONFLICT DO NOTHING`)
	id, account := 0, 0
	if err := queryRowContext(`UPDATE cloud_reads SET state = 'running', started_at = CURRENT_TIMESTAMP, heartbeat_at = CURRENT_TIMESTAMP
		WHERE id = (SELECT id FROM cloud_reads WHERE state = 'queued' ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING id, cloud_account_id`).Scan(&id, &account); err != nil {
		return
	}
	runCloudRead(id, account)
	sendWeeklySavings(time.Now().UTC())
}

func runCloudRead(id, account int) {
	finish := startWork(cloudWork, id)
	defer finish()
	ctx, cancel := context.WithTimeout(context.Background(), cloudReadLongest)
	defer cancel()
	facts, err := readCloudAccount(ctx, account)
	if err == nil {
		err = saveCloudFacts(account, facts, time.Now().UTC())
	}
	if err != nil {
		log.Printf("[Cloud] account %d: %v", account, err)
		saveOrLog("The end of a cloud read", `UPDATE cloud_reads SET state = 'failed', error = $2, finished_at = CURRENT_TIMESTAMP WHERE id = $1`, id, "The account could not be read: "+cutText(err.Error(), 300)+".")
		return
	}
	saveOrLog("The end of a cloud read", `UPDATE cloud_reads SET state = 'done', regions = $2, problems_json = $3, resources = $4, finished_at = CURRENT_TIMESTAMP WHERE id = $1`,
		id, len(facts.Regions), encodeJSONString(facts.Problems), len(facts.Instances)+len(facts.Volumes)+len(facts.Snapshots)+len(facts.Others))
}

type mapResource struct {
	ID, Name, Kind, Region, State string
	Tags                          map[string]string
	Facts                         map[string]any
}

func (f cloudFacts) resources() []mapResource {
	out := []mapResource{}
	for _, i := range f.Instances {
		facts := map[string]any{"type": i.Type}
		addNetwork(facts, i.Network, i.Reach)
		if i.AverageCPU != nil {
			facts["average_cpu"], facts["highest_cpu"] = round2(*i.AverageCPU), round2(*i.HighestCPU)
		}
		out = append(out, mapResource{i.ID, i.Tags["Name"], "server", i.Region, i.State, i.Tags, facts})
	}
	for _, v := range f.Volumes {
		out = append(out, mapResource{v.ID, v.Tags["Name"], "disk", v.Region, map[bool]string{true: "unused", false: "in use"}[v.Instance == ""], v.Tags, map[string]any{"type": v.Type, "size_gb": v.SizeGB, "server": v.Instance}})
	}
	for _, s := range f.Snapshots {
		out = append(out, mapResource{s.ID, s.Tags["Name"], "snapshot", s.Region, "saved", s.Tags, map[string]any{"disk": s.Volume, "size_gb": s.SizeGB, "made_at": s.Started}})
	}
	for _, o := range f.Others {
		facts := map[string]any{"type": o.Tags["opstrellis:type"], "backup_days": o.Tags["opstrellis:backup-days"]}
		addNetwork(facts, o.Network, o.Reach)
		out = append(out, mapResource{o.ID, o.Name, o.Kind, o.Region, o.State, o.Tags, facts})
	}
	return out
}

func addNetwork(facts map[string]any, network string, reach *cloudReach) {
	if network != "" {
		facts["network"] = network
	}
	if reach != nil {
		facts["reach"] = reach
	}
}

func tagOf(tags map[string]string, names ...string) string {
	for _, name := range names {
		for key, value := range tags {
			if strings.EqualFold(key, name) && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
	}
	return ""
}

func environmentOf(tags map[string]string) string {
	return strings.ToLower(tagOf(tags, "environment", "env", "stage"))
}
func ownerOf(tags map[string]string) string { return tagOf(tags, "owner", "team") }
func serviceOf(tags map[string]string) string {
	return tagOf(tags, "service", "app", "application", "kubernetes.io/created-for/pvc/name")
}
func round2(value float64) float64 { return float64(int64(value*100+0.5)) / 100 }

func saveCloudFacts(account int, facts cloudFacts, now time.Time) error {
	record, err := getCloudAccountByID(account)
	if err != nil || record == nil {
		return errors.New("the account was not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	tx, err := DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, day := range facts.Bill {
		if _, err := tx.ExecContext(ctx, `INSERT INTO cloud_bill_days (cloud_account_id, day, service, usage_type, amount, quantity, currency) VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (cloud_account_id, day, service, usage_type) DO UPDATE SET amount = $5, quantity = $6, currency = $7`, account, day.Day, day.Service, day.Usage, day.Amount, day.Quantity, facts.Currency); err != nil {
			return err
		}
	}
	for _, r := range facts.resources() {
		tags, err := json.Marshal(r.Tags)
		if err != nil {
			return err
		}
		details, err := json.Marshal(r.Facts)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO cloud_resources (cloud_account_ref, team_slug, cloud, account_id, account_name, environment, region, service_type, resource_id, display_name, status, owner_name, service_name, tags_json, facts_json, seen_at, updated_at)
			VALUES ($1,$2,$16,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,CURRENT_TIMESTAMP)
			ON CONFLICT (cloud_account_ref, resource_id) WHERE cloud_account_ref IS NOT NULL DO UPDATE SET environment=$5, service_type=$7, display_name=$9, status=$10,
				owner_name = CASE WHEN $11 <> '' THEN $11 ELSE cloud_resources.owner_name END, service_name = CASE WHEN cloud_resources.service_confirmed THEN cloud_resources.service_name ELSE $12 END, tags_json=$13, facts_json=$14, seen_at=$15, updated_at=CURRENT_TIMESTAMP, gone_at=NULL`,
			account, record.TeamSlug, record.AccountID, record.DisplayName, cutText(environmentOf(r.Tags), 30), r.Region, r.Kind, cutText(r.ID, 250), cutText(firstNonEmpty(r.Name, r.ID), 250), cutText(r.State, 60), cutText(ownerOf(r.Tags), 200), cutText(serviceOf(r.Tags), 200), string(tags), string(details), now, record.Provider); err != nil {
			return err
		}
	}
	for _, o := range facts.Others {
		if o.SizeGB <= 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO capacity_points (cloud_account_id, resource_id, day, used_gb, size_gb) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (cloud_account_id, resource_id, day) DO UPDATE SET used_gb = $4, size_gb = $5`,
			account, cutText(o.ID, 250), now.Format(time.DateOnly), o.UsedGB, o.SizeGB); err != nil {
			return err
		}
	}
	complete := len(facts.Problems) == 0 && len(facts.Regions) > 0
	if complete { // A part that could not be read must not look removed.
		if _, err := tx.ExecContext(ctx, `UPDATE cloud_resources SET gone_at = $2, status = 'removed' WHERE cloud_account_ref = $1 AND seen_at < $2 AND gone_at IS NULL`, account, now); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	recordSpendingJumps(*record, summarizeBill(facts.Bill, facts.Currency, now))
	return saveFoundSavings(account, findSavings(facts, now), facts, complete, now)
}

func sortedKeys[V any](items map[string]V) []string {
	keys := make([]string, 0, len(items))
	for key := range items {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
