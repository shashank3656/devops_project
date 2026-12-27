package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// foundSaving is one way to pay less. Fixed rules find it, and the amount comes only from the bill of the account.
// When the bill does not show a price, the amount stays empty, which means unknown.
type foundSaving struct {
	Kind, Resource, Name, Region, Environment, Owner string
	Title, Why, Steps, Undo, Risk, Code              string
	Monthly                                          *float64
	Counted                                          string
	Usage                                            string // the line of the bill that must go down
}

const (
	hoursInMonth   = 730.0
	daysInMonth    = 30.4
	billStillMoves = 2 // AWS still changes the last two days
)

// The start of a usage type names the region. us-east-1 has none.
var awsBillRegions = map[string]string{
	"us-east-2": "USE2-", "us-west-1": "USW1-", "us-west-2": "USW2-", "ca-central-1": "CAN1-", "eu-west-1": "EU-", "eu-west-2": "EUW2-", "eu-west-3": "EUW3-", "eu-central-1": "EUC1-",
	"eu-north-1": "EUN1-", "eu-south-1": "EUS1-", "ap-south-1": "APS3-", "ap-southeast-1": "APS1-", "ap-southeast-2": "APS2-", "ap-northeast-1": "APN1-", "ap-northeast-2": "APN2-",
	"ap-northeast-3": "APN3-", "ap-east-1": "APE1-", "sa-east-1": "SAE1-", "me-south-1": "MES1-", "af-south-1": "AFS1-",
}

type billReader struct {
	amount, quantity map[string]float64
	days             map[string]map[string]float64 // usage type, day
	service          map[string]string
	first, last      string
	counted          int
}

// readBill keeps the last 30 finished days.
func readBill(lines []billDay, now time.Time) billReader {
	b := billReader{amount: map[string]float64{}, quantity: map[string]float64{}, days: map[string]map[string]float64{}, service: map[string]string{}}
	b.last = now.UTC().AddDate(0, 0, -billStillMoves-1).Format(time.DateOnly)
	b.first = now.UTC().AddDate(0, 0, -billStillMoves-30).Format(time.DateOnly)
	seen := map[string]bool{}
	for _, line := range lines {
		if line.Day < b.first || line.Day > b.last {
			continue
		}
		seen[line.Day] = true
		b.amount[line.Usage] += line.Amount
		b.quantity[line.Usage] += line.Quantity
		b.service[line.Usage] = line.Service
		if b.days[line.Usage] == nil {
			b.days[line.Usage] = map[string]float64{}
		}
		b.days[line.Usage][line.Day] += line.Amount
	}
	b.counted = len(seen)
	return b
}

func usageIn(region, kind string) (string, bool) {
	if region == "us-east-1" {
		return kind, true
	}
	prefix, ok := awsBillRegions[region]
	return prefix + kind, ok
}

// price is what this account paid for one unit. Unknown when the bill has no such line.
func (b billReader) price(region, kind string) (float64, string, bool) {
	usage, ok := usageIn(region, kind)
	if !ok || b.quantity[usage] <= 0 || b.amount[usage] <= 0 {
		return 0, usage, false
	}
	return b.amount[usage] / b.quantity[usage], usage, true
}

var serverSizes = []string{"nano", "micro", "small", "medium", "large", "xlarge", "2xlarge", "4xlarge", "8xlarge", "16xlarge"}

func smallerServer(kind string) string {
	family, size, ok := strings.Cut(kind, ".")
	at := slices.Index(serverSizes, size)
	if !ok || at < 1 {
		return ""
	}
	return family + "." + serverSizes[at-1]
}

func isTestPlace(environment string) bool {
	return slices.Contains([]string{"dev", "development", "test", "testing", "qa", "uat", "stage", "staging", "sandbox", "preview", "demo"}, environment)
}

func money(amount float64) *float64 {
	if amount <= 0 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return nil
	}
	amount = math.Round(amount*100) / 100
	return &amount
}

const (
	unknownPrice = "The bill does not show a price for this, so the amount is unknown."
	terraformFor = "# Change this in the Terraform code that owns %s, then review the plan before you apply it.\n%s"
)

func findSavings(f cloudFacts, now time.Time) []foundSaving {
	if f.Cloud != "" {
		return otherCloudSavings(f, now)
	}
	bill, out := readBill(f.Bill, now), []foundSaving{}
	add := func(s foundSaving, tags map[string]string) {
		s.Name, s.Environment, s.Owner = firstNonEmpty(s.Name, tags["Name"]), environmentOf(tags), ownerOf(tags)
		if s.Counted == "" {
			s.Counted = unknownPrice
		}
		out = append(out, s)
	}
	diskCost := func(region, kind string, size int) (*float64, string, string) {
		price, usage, ok := bill.price(region, "EBS:VolumeUsage."+kind)
		if kind == "standard" {
			price, usage, ok = bill.price(region, "EBS:VolumeUsage")
		}
		if !ok {
			return nil, "", usage
		}
		return money(price * float64(size)), fmt.Sprintf("%d GB × %.4f %s, the price on your own bill.", size, price, f.Currency), usage
	}
	disks := map[string]cloudVolume{}
	for _, v := range f.Volumes {
		disks[v.ID] = v
		amount, how, usage := diskCost(v.Region, v.Type, v.SizeGB)
		if v.Instance == "" && now.Sub(v.Created) > 7*24*time.Hour {
			add(foundSaving{Kind: "unused disk", Resource: v.ID, Region: v.Region, Title: "Remove a disk that no server uses", Why: fmt.Sprintf("This %d GB disk is not attached to a server.", v.SizeGB),
				Steps: "Ask the owner. Make a snapshot, check that it finished, then delete the disk.", Undo: "Make a new disk from the snapshot.", Risk: "medium", Monthly: amount, Counted: how, Usage: usage,
				Code: fmt.Sprintf("aws ec2 create-snapshot --region %[1]s --volume-id %[2]s\naws ec2 wait snapshot-completed --region %[1]s --snapshot-ids <new snapshot>\naws ec2 delete-volume --region %[1]s --volume-id %[2]s", v.Region, v.ID)}, v.Tags)
			continue
		}
		if v.Type == "gp2" && v.Instance != "" {
			s := foundSaving{Kind: "older disk type", Resource: v.ID, Region: v.Region, Title: "Move a disk to the newer gp3 type", Why: fmt.Sprintf("This %d GB disk uses the older gp2 type.", v.SizeGB),
				Steps: "Change the type to gp3. The server keeps running. Large disks need their old speed set by hand.", Undo: "Change the type back to gp2 after six hours.", Risk: "low", Usage: usage, Code: fmt.Sprintf(terraformFor, v.ID, "type = \"gp3\"")}
			if newer, _, ok := diskCost(v.Region, "gp3", v.SizeGB); amount != nil && newer != nil && ok != "" {
				s.Monthly, s.Counted = money(*amount-*newer), "The gp2 price less the gp3 price, both from your own bill."
			}
			add(s, v.Tags)
		}
	}
	for _, i := range f.Instances {
		if i.State == "stopped" {
			if i.Stopped.IsZero() || now.Sub(i.Stopped) < 30*24*time.Hour || len(i.Disks) == 0 {
				continue
			}
			total, known, usage, size := 0.0, true, "", 0
			for _, id := range i.Disks {
				amount, _, line := diskCost(i.Region, disks[id].Type, disks[id].SizeGB)
				size += disks[id].SizeGB
				if amount == nil {
					known = false
					continue
				}
				total, usage = total+*amount, line
			}
			s := foundSaving{Kind: "stopped server", Resource: i.ID, Region: i.Region, Title: "Remove a server that has been off for a month", Why: fmt.Sprintf("It is off since %s, but you still pay for its %d GB of disks.", i.Stopped.Format("2 Jan 2006"), size),
				Steps: "Ask the owner. Make an image of the server, then delete the server and its disks.", Undo: "Start a new server from the image.", Risk: "medium", Usage: usage,
				Code: fmt.Sprintf("aws ec2 create-image --region %[1]s --instance-id %[2]s --name before-removal-%[2]s\n# Check that the image is ready, then:\naws ec2 terminate-instances --region %[1]s --instance-ids %[2]s", i.Region, i.ID)}
			if known {
				s.Monthly, s.Counted = money(total), "The size of its disks × the price on your own bill."
			}
			add(s, i.Tags)
			continue
		}
		if i.State != "running" {
			continue
		}
		hour, usage, priced := bill.price(i.Region, "BoxUsage:"+i.Type)
		cost := func(part float64, words string) (*float64, string) {
			if !priced {
				return nil, ""
			}
			return money(hour * hoursInMonth * part), fmt.Sprintf("%.4f %s an hour on your own bill × %d hours × %s.", hour, f.Currency, int(hoursInMonth), words)
		}
		if i.AverageCPU != nil {
			average, highest := *i.AverageCPU, *i.HighestCPU
			if average < 2 && highest < 5 {
				s := foundSaving{Kind: "idle server", Resource: i.ID, Region: i.Region, Title: "Turn off a server that does almost nothing", Why: fmt.Sprintf("In 14 days its processor was %.1f%% busy on average and never above %.1f%%. Memory and network were not checked.", average, highest),
					Steps: "Ask the owner what it does. Stop it for a week. If nobody misses it, remove it.", Undo: "Start the server again.", Risk: "medium", Usage: usage, Code: fmt.Sprintf("aws ec2 stop-instances --region %s --instance-ids %s", i.Region, i.ID)}
				s.Monthly, s.Counted = cost(1, "the whole price")
				add(s, i.Tags)
				continue
			}
			if smaller := smallerServer(i.Type); smaller != "" && average < 10 && highest < 40 {
				s := foundSaving{Kind: "oversized server", Resource: i.ID, Region: i.Region, Title: "Use a smaller server", Why: fmt.Sprintf("In 14 days its processor was %.1f%% busy on average and at most %.1f%%. Memory was not checked, so look at it first.", average, highest),
					Steps: "Check memory. Change " + i.Type + " to " + smaller + " at a quiet time. The server restarts once.", Undo: "Change the size back to " + i.Type + ".", Risk: "medium", Usage: usage, Code: fmt.Sprintf(terraformFor, i.ID, "instance_type = \""+smaller+"\"")}
				s.Monthly, s.Counted = cost(.5, "half, because one size down costs half")
				if small, _, ok := bill.price(i.Region, "BoxUsage:"+smaller); ok && priced {
					s.Monthly, s.Counted = money((hour-small)*hoursInMonth), "The price of "+i.Type+" less the price of "+smaller+", both from your own bill."
				}
				add(s, i.Tags)
			}
		}
		if isTestPlace(environmentOf(i.Tags)) {
			s := foundSaving{Kind: "runs at night", Resource: i.ID, Region: i.Region, Title: "Turn a test server off at night and at weekends", Why: "It is marked as " + environmentOf(i.Tags) + " and runs all the time.",
				Steps: "Run it on work days from 8:00 to 20:00 only.", Undo: "Remove the two schedules and start the server.", Risk: "low", Usage: usage, Code: offHoursCode(i.ID)}
			s.Monthly, s.Counted = cost(1-60.0/168, "the 108 of 168 hours a week it would be off")
			add(s, i.Tags)
		}
	}
	newest := map[string]time.Time{}
	for _, s := range f.Snapshots {
		if s.Started.After(newest[s.Volume]) {
			newest[s.Volume] = s.Started
		}
	}
	for _, s := range f.Snapshots {
		// The newest snapshot of a disk is never offered, because it can be the last backup.
		if s.UsedByImage || s.Volume == "" || s.Volume == "vol-ffffffff" || now.Sub(s.Started) < 180*24*time.Hour || !newest[s.Volume].After(s.Started) {
			continue
		}
		usage, _ := usageIn(s.Region, "EBS:SnapshotUsage")
		add(foundSaving{Kind: "old snapshot", Resource: s.ID, Region: s.Region, Title: "Remove an old snapshot", Why: fmt.Sprintf("It is from %s. A newer snapshot of the same disk exists, and no image uses this one.", s.Started.Format("2 Jan 2006")),
			Steps: "Check your rules for keeping backups. Then delete it.", Undo: "There is no way back. The newer snapshot stays.", Risk: "high", Usage: usage,
			Counted: "AWS bills only the changed part of a snapshot, so the amount is unknown.", Code: fmt.Sprintf("aws ec2 delete-snapshot --region %s --snapshot-id %s", s.Region, s.ID)}, s.Tags)
	}
	for _, o := range f.Others {
		if o.Idle == nil || !*o.Idle {
			continue
		}
		hourly := func(kinds ...string) (*float64, string, string) {
			for _, kind := range kinds {
				if price, usage, ok := bill.price(o.Region, kind); ok {
					return money(price * hoursInMonth), fmt.Sprintf("%.4f %s an hour on your own bill × %d hours.", price, f.Currency, int(hoursInMonth)), usage
				}
			}
			return nil, "", ""
		}
		switch o.Kind {
		case "address":
			s := foundSaving{Kind: "unused address", Resource: o.ID, Name: o.Name, Region: o.Region, Title: "Give back a fixed address nobody uses", Why: "This address is not connected to anything.",
				Steps: "Check that no DNS name or allow list uses it. Then give it back.", Undo: "You can ask for a new address, but not for the same one.", Risk: "medium", Code: fmt.Sprintf("aws ec2 release-address --region %s --allocation-id %s", o.Region, o.ID)}
			s.Monthly, s.Counted, s.Usage = hourly("PublicIPv4:IdleAddress", "ElasticIP:IdleAddress")
			add(s, o.Tags)
		case "nat":
			s := foundSaving{Kind: "unused network gateway", Resource: o.ID, Region: o.Region, Title: "Remove a network gateway without traffic", Why: "No data went out through this NAT gateway in 14 days.",
				Steps: "Check the route tables that point to it. Remove the routes, then the gateway.", Undo: "Make a new gateway and add the routes again. Its address changes.", Risk: "medium", Code: fmt.Sprintf(terraformFor, o.ID, "# Remove the aws_nat_gateway block and the routes that use it.")}
			s.Monthly, s.Counted, s.Usage = hourly("NatGateway-Hours")
			add(s, o.Tags)
		}
	}
	out = append(out, savingsOnBill(bill, f.Currency)...)
	slices.SortStableFunc(out, func(a, b foundSaving) int { return cmp.Compare(amountOf(b.Monthly), amountOf(a.Monthly)) })
	return out
}

func amountOf(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}

func offHoursCode(id string) string {
	return `# Two schedules turn the server on and off on work days. Set the time zone and the role.
resource "aws_scheduler_schedule" "stop" {
  name                         = "stop-` + id + `"
  schedule_expression          = "cron(0 20 ? * MON-FRI *)"
  schedule_expression_timezone = "UTC"
  flexible_time_window { mode = "OFF" }
  target {
    arn      = "arn:aws:scheduler:::aws-sdk:ec2:stopInstances"
    role_arn = var.scheduler_role_arn
    input    = jsonencode({ InstanceIds = ["` + id + `"] })
  }
}
resource "aws_scheduler_schedule" "start" {
  name                         = "start-` + id + `"
  schedule_expression          = "cron(0 8 ? * MON-FRI *)"
  schedule_expression_timezone = "UTC"
  flexible_time_window { mode = "OFF" }
  target {
    arn      = "arn:aws:scheduler:::aws-sdk:ec2:startInstances"
    role_arn = var.scheduler_role_arn
    input    = jsonencode({ InstanceIds = ["` + id + `"] })
  }
}`
}

// savingsOnBill finds what only the bill shows: extra fees, steady use, data transfer and AI.
func savingsOnBill(b billReader, currency string) []foundSaving {
	out := []foundSaving{}
	if b.counted == 0 {
		return out
	}
	month := func(usage string) float64 { return b.amount[usage] / float64(b.counted) * daysInMonth }
	total, transfer, ai := 0.0, 0.0, 0.0
	for _, usage := range sortedKeys(b.amount) {
		total += month(usage)
		lower := strings.ToLower(usage)
		service := strings.ToLower(b.service[usage])
		if strings.Contains(lower, "datatransfer") || strings.Contains(lower, "natgateway-bytes") {
			transfer += month(usage)
		}
		if strings.Contains(service, "bedrock") || strings.Contains(service, "sagemaker") {
			ai += month(usage)
		}
		if strings.Contains(lower, "extendedsupport") && month(usage) >= 1 {
			out = append(out, foundSaving{Kind: "old version fee", Resource: "bill:" + usage, Name: b.service[usage], Title: "Stop paying extra for an old version", Why: "AWS asks an extra fee because " + b.service[usage] + " runs a version it no longer supports.",
				Steps: "Upgrade to a supported version, first on a test copy.", Undo: "Restore from the backup you make before the upgrade.", Risk: "medium", Monthly: money(month(usage)), Counted: "This fee on your bill of the last 30 days.", Usage: usage})
		}
		if strings.Contains(lower, "boxusage:") && b.counted >= 28 && len(b.days[usage]) == b.counted && month(usage) >= 50 {
			low, high := math.MaxFloat64, 0.0
			for _, amount := range b.days[usage] {
				low, high = min(low, amount), max(high, amount)
			}
			if low > high*.8 {
				out = append(out, foundSaving{Kind: "steady use", Resource: "bill:" + usage, Name: usage, Title: "Ask about a lower price for steady use", Why: fmt.Sprintf("You pay about %.0f %s a month for this server type, and it was the same every day for a month.", month(usage), currency),
					Steps: "First do the other savings for these servers. Then compare one-year Savings Plans in the AWS console with finance. OpsTrellis never buys one.", Undo: "A plan can't be cancelled before it ends.", Risk: "high", Counted: "The saving depends on the plan you choose, so it is unknown."})
			}
		}
	}
	if transfer >= 20 && transfer > total*.1 {
		out = append(out, foundSaving{Kind: "data transfer", Resource: "bill:data-transfer", Title: "Look at your data transfer", Why: fmt.Sprintf("Moving data costs about %.0f %s a month. That is %.0f%% of your bill.", transfer, currency, transfer/total*100),
			Steps: "Use private endpoints for S3 and ECR. Keep services that talk a lot in one zone.", Undo: "Remove the endpoint.", Risk: "low", Counted: "The saving depends on where the data goes, so it is unknown."})
	}
	if ai >= 20 && ai > total*.05 {
		out = append(out, foundSaving{Kind: "AI use", Resource: "bill:ai", Title: "Look at your AI use", Why: fmt.Sprintf("AI services cost about %.0f %s a month.", ai, currency),
			Steps: "Use a smaller model for simple questions, keep repeated text in the prompt cache, and turn off endpoints nobody calls.", Undo: "Change the model back.", Risk: "low", Counted: "The saving depends on the model you choose, so it is unknown."})
	}
	return out
}

// ---- saving, proof ----

func saveFoundSavings(account int, found []foundSaving, facts cloudFacts, complete bool, now time.Time) error {
	for _, s := range found {
		if _, err := execContext(`INSERT INTO cloud_savings (cloud_account_id, kind, resource_id, resource_name, region, environment, owner, title, why, steps, undo, risk, code, monthly, currency, counted_how, usage_type, seen_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
			ON CONFLICT (cloud_account_id, kind, resource_id) DO UPDATE SET resource_name=$4, environment=$6, owner=CASE WHEN $7 <> '' THEN $7 ELSE cloud_savings.owner END, why=$9, steps=$10, code=$13, counted_how=$16, usage_type=$17, seen_at=$18, still_there=TRUE,
				monthly = CASE WHEN cloud_savings.state IN ('changed','proven') THEN cloud_savings.monthly ELSE $14 END,
				state = CASE WHEN cloud_savings.state = 'gone' THEN 'found' ELSE cloud_savings.state END`,
			account, s.Kind, s.Resource, s.Name, s.Region, s.Environment, s.Owner, s.Title, s.Why, s.Steps, s.Undo, s.Risk, s.Code, s.Monthly, facts.Currency, s.Counted, s.Usage, now); err != nil {
			return err
		}
	}
	if !complete {
		return nil
	}
	if _, err := execContext(`UPDATE cloud_savings SET still_there = FALSE, state = CASE WHEN state IN ('found','planned','approved') THEN 'gone' ELSE state END WHERE cloud_account_id = $1 AND seen_at < $2`, account, now); err != nil {
		return err
	}
	return proveSavings(account, now)
}

type savingProof struct {
	Monthly *float64
	Words   string
	Done    bool
}

// provenSaving compares the line of the bill before and after the change. It never uses an estimate as proof.
func provenSaving(lines []billDay, usage string, expected *float64, changed, now time.Time, stillThere bool) savingProof {
	if stillThere {
		return savingProof{Words: "The last read still found it, so nothing is proven yet."}
	}
	if usage == "" {
		return savingProof{Words: "No single line of the bill shows this change, so it can't be proven here."}
	}
	day := changed.UTC().Format(time.DateOnly)
	from, last := changed.UTC().AddDate(0, 0, -14).Format(time.DateOnly), now.UTC().AddDate(0, 0, -billStillMoves-1).Format(time.DateOnly)
	before, after, daysBefore, daysAfter := 0.0, 0.0, map[string]bool{}, map[string]bool{}
	for _, line := range lines { // Days without this line still count, because the bill lists only what was used.
		if line.Day >= from && line.Day < day {
			daysBefore[line.Day] = true
			if line.Usage == usage {
				before += line.Amount
			}
		}
		if line.Day > day && line.Day <= last {
			daysAfter[line.Day] = true
			if line.Usage == usage {
				after += line.Amount
			}
		}
	}
	if len(daysBefore) < 7 || len(daysAfter) < 7 {
		return savingProof{Words: "The bill needs seven full days before and after the change."}
	}
	drop := (before/float64(len(daysBefore)) - after/float64(len(daysAfter))) * daysInMonth
	if drop <= 0 {
		return savingProof{Words: "This line of the bill did not go down. Something else may have grown.", Done: true}
	}
	words := "This line of the bill went down after the change."
	if expected != nil && drop > *expected { // Other changes helped, so only the expected part counts.
		drop, words = *expected, "This line of the bill went down by more than expected. Only the expected part is counted."
	}
	return savingProof{Monthly: money(drop), Words: words, Done: true}
}

type savingToProve struct {
	id          int
	kind, usage string
	monthly     *float64
	changed     time.Time
	there       bool
}

func proveSavings(account int, now time.Time) error {
	items, err := savingsToProve(account)
	if err != nil || len(items) == 0 {
		return err
	}
	bill, _, err := loadBill([]int{account}, now.AddDate(0, 0, -120))
	if err != nil {
		return err
	}
	for _, w := range items {
		// A server that sleeps at night is still there in the day, so only the bill can tell.
		proof := provenSaving(bill, w.usage, w.monthly, w.changed, now, w.there && w.kind != "runs at night")
		state := "changed"
		if proof.Monthly != nil {
			state = "proven"
		} else if proof.Done {
			state = "not proven"
		}
		if _, err := execContext(`UPDATE cloud_savings SET state = $2, proven_monthly = $3, proof = $4 WHERE id = $1`, w.id, state, proof.Monthly, proof.Words); err != nil {
			return err
		}
	}
	return nil
}

func savingsToProve(account int) ([]savingToProve, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT id, kind, usage_type, monthly, changed_at, still_there FROM cloud_savings WHERE cloud_account_id = $1 AND state = 'changed' AND changed_at IS NOT NULL`, account)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	items := []savingToProve{}
	for rows.Next() {
		var w savingToProve
		if err := rows.Scan(&w.id, &w.kind, &w.usage, &w.monthly, &w.changed, &w.there); err != nil {
			return nil, err
		}
		items = append(items, w)
	}
	return items, rows.Err()
}

// loadBill gives the bill in one currency, the one with the most lines. Amounts in two currencies can't be added.
func loadBill(accounts []int, since time.Time) ([]billDay, string, error) {
	rows, cancel, err := queryRowsWithTimeout(`SELECT to_char(day, 'YYYY-MM-DD'), service, usage_type, amount, quantity, currency FROM cloud_bill_days WHERE cloud_account_id = ANY(string_to_array($1, ',')::int[]) AND day >= $2::date`, joinNumbers(accounts), since.Format(time.DateOnly))
	if err != nil {
		return nil, "", err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	kinds := map[string][]billDay{}
	for rows.Next() {
		var line billDay
		currency := ""
		if err := rows.Scan(&line.Day, &line.Service, &line.Usage, &line.Amount, &line.Quantity, &currency); err != nil {
			return nil, "", err
		}
		kinds[currency] = append(kinds[currency], line)
	}
	out, main := []billDay{}, "USD"
	for _, currency := range sortedKeys(kinds) {
		if len(kinds[currency]) > len(out) {
			out, main = kinds[currency], currency
		}
	}
	return out, main, rows.Err()
}
