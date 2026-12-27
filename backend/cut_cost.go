package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// "Cut my cloud cost" shows the bill, where it grew, and what would make it smaller. OpsTrellis only reads the
// account. A person makes each change, another person approves it, and the next bill proves it.

type savingView struct {
	ID          int        `json:"id"`
	AccountID   int        `json:"account_id"`
	Account     string     `json:"account"`
	Kind        string     `json:"kind"`
	Resource    string     `json:"resource"`
	Name        string     `json:"name"`
	Region      string     `json:"region"`
	Environment string     `json:"environment"`
	Owner       string     `json:"owner"`
	Title       string     `json:"title"`
	Why         string     `json:"why"`
	Steps       string     `json:"steps"`
	Undo        string     `json:"undo"`
	Risk        string     `json:"risk"`
	Code        string     `json:"code"`
	Monthly     *float64   `json:"monthly"`
	Currency    string     `json:"currency"`
	Counted     string     `json:"counted"`
	State       string     `json:"state"`
	Note        string     `json:"note"`
	PlannedBy   int        `json:"-"`
	PlannedName string     `json:"planned_by"`
	ApprovedBy  string     `json:"approved_by"`
	ChangedAt   *time.Time `json:"changed_at"`
	Proven      *float64   `json:"proven_monthly"`
	Proof       string     `json:"proof"`
	FoundAt     time.Time  `json:"found_at"`
	CanApprove  bool       `json:"can_approve"`
	projectID   int
}

type cutAccount struct {
	ID       int        `json:"id"`
	Name     string     `json:"name"`
	Number   string     `json:"number"`
	Provider string     `json:"provider"`
	Daily    bool       `json:"daily"`
	Weekly   bool       `json:"weekly_message"`
	CanRead  bool       `json:"can_read"`
	State    string     `json:"state"` // never, queued, running, done, failed
	Problem  string     `json:"problem"`
	Missed   []string   `json:"missed"`
	ReadAt   *time.Time `json:"read_at"`
}

type billService struct {
	Name   string  `json:"name"`
	Amount float64 `json:"amount"`
}

type billRise struct {
	Service string  `json:"service"`
	Day     string  `json:"day"`
	Amount  float64 `json:"amount"`
	Usual   float64 `json:"usual"`
}

type billSummary struct {
	Known    bool          `json:"known"`
	Currency string        `json:"currency"`
	From     string        `json:"from"`
	To       string        `json:"to"`
	Total    float64       `json:"total"`
	Services []billService `json:"services"`
	Days     []billService `json:"days"`
	Forecast *float64      `json:"forecast"`
	Rises    []billRise    `json:"rises"`
}

func accountIDs(accounts []cloudAccountRecord) []int {
	ids := []int{}
	for _, a := range accounts {
		ids = append(ids, a.ID)
	}
	return ids
}

func joinNumbers(ids []int) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.Itoa(id)
	}
	return strings.Join(parts, ",")
}

func summarizeBill(lines []billDay, currency string, now time.Time) billSummary {
	bill := readBill(lines, now)
	out := billSummary{Currency: currency, From: bill.first, To: bill.last, Services: []billService{}, Days: []billService{}, Rises: []billRise{}}
	if bill.counted == 0 {
		return out
	}
	out.Known = true
	services, days, byService := map[string]float64{}, map[string]float64{}, map[string]map[string]float64{}
	month, monthDays := 0.0, map[string]bool{}
	thisMonth := now.UTC().Format("2006-01")
	for _, line := range lines {
		if line.Day > bill.last {
			continue
		}
		if strings.HasPrefix(line.Day, thisMonth) {
			month += line.Amount
			monthDays[line.Day] = true
		}
		if line.Day < bill.first {
			continue
		}
		out.Total += line.Amount
		services[line.Service] += line.Amount
		days[line.Day] += line.Amount
		if byService[line.Service] == nil {
			byService[line.Service] = map[string]float64{}
		}
		byService[line.Service][line.Day] += line.Amount
	}
	out.Total = round2(out.Total)
	for _, name := range sortedKeys(services) {
		if services[name] >= .01 {
			out.Services = append(out.Services, billService{name, round2(services[name])})
		}
	}
	slices.SortStableFunc(out.Services, func(a, b billService) int { return cmp.Compare(b.Amount, a.Amount) })
	order := sortedKeys(days)
	for _, day := range order {
		out.Days = append(out.Days, billService{day, round2(days[day])})
	}
	if len(order) >= 14 { // The rest of the month costs about as much a day as the last two weeks.
		recent := 0.0
		for _, day := range order[len(order)-14:] {
			recent += days[day] / 14
		}
		first := time.Date(now.UTC().Year(), now.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
		left := first.AddDate(0, 1, 0).Sub(first).Hours()/24 - float64(len(monthDays))
		out.Forecast = money(month + recent*left)
		latest := order[len(order)-1]
		for _, name := range sortedKeys(byService) {
			usual := 0.0
			for _, day := range order[len(order)-14 : len(order)-1] {
				usual += byService[name][day] / 13
			}
			if amount := byService[name][latest]; amount-usual >= 5 && amount > usual*1.5 {
				out.Rises = append(out.Rises, billRise{name, latest, round2(amount), round2(usual)})
			}
		}
	}
	return out
}

// bestSavings adds up savings, but counts each resource once, because one server can't be both removed and made smaller.
func bestSavings(items []savingView, use func(savingView) *float64) float64 {
	best := map[string]float64{}
	for _, s := range items {
		if amount := use(s); amount != nil {
			key := strconv.Itoa(s.AccountID) + "|" + s.Resource
			best[key] = max(best[key], *amount)
		}
	}
	total := 0.0
	for _, amount := range best {
		total += amount
	}
	return round2(total)
}

func possibleSaving(s savingView) *float64 {
	if s.State == "found" || s.State == "planned" || s.State == "approved" {
		return s.Monthly
	}
	return nil
}

func loadSavings(accounts []cloudAccountRecord, id int) ([]savingView, error) {
	names, projects := map[int]string{}, map[int]int{}
	for _, a := range accounts {
		names[a.ID], projects[a.ID] = firstNonEmpty(a.DisplayName, a.AccountID), a.ProjectID
	}
	rows, cancel, err := queryRowsWithTimeout(`SELECT s.id, s.cloud_account_id, s.kind, s.resource_id, s.resource_name, s.region, s.environment, s.owner, s.title, s.why, s.steps, s.undo, s.risk, s.code, s.monthly, s.currency, s.counted_how, s.state, s.note,
			COALESCE(s.planned_by, 0), COALESCE(p.username, ''), COALESCE(a.username, ''), s.changed_at, s.proven_monthly, s.proof, s.found_at
		FROM cloud_savings s LEFT JOIN users p ON p.id = s.planned_by LEFT JOIN users a ON a.id = s.approved_by
		WHERE s.cloud_account_id = ANY(string_to_array($1, ',')::int[]) AND ($2 = 0 OR s.id = $2) AND s.state <> 'gone' ORDER BY s.monthly DESC NULLS LAST, s.id LIMIT 500`, joinNumbers(accountIDs(accounts)), id)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	out := []savingView{}
	for rows.Next() {
		var s savingView
		if err := rows.Scan(&s.ID, &s.AccountID, &s.Kind, &s.Resource, &s.Name, &s.Region, &s.Environment, &s.Owner, &s.Title, &s.Why, &s.Steps, &s.Undo, &s.Risk, &s.Code, &s.Monthly, &s.Currency, &s.Counted, &s.State, &s.Note,
			&s.PlannedBy, &s.PlannedName, &s.ApprovedBy, &s.ChangedAt, &s.Proven, &s.Proof, &s.FoundAt); err != nil {
			return nil, err
		}
		s.Account, s.projectID = names[s.AccountID], projects[s.AccountID]
		out = append(out, s)
	}
	return out, rows.Err()
}

func loadCutAccounts(userID int, accounts []cloudAccountRecord) ([]cutAccount, error) {
	out := []cutAccount{}
	for _, a := range accounts {
		item := cutAccount{ID: a.ID, Name: firstNonEmpty(a.DisplayName, a.AccountID), Number: a.AccountID, Provider: a.Provider, CanRead: cloudCanBeRead(a.Provider) && userCanOperateCost(userID, a.ProjectID), State: "never", Missed: []string{}}
		out = append(out, item)
	}
	rows, cancel, err := queryRowsWithTimeout(`SELECT a.id, COALESCE(s.daily, FALSE), COALESCE(s.weekly_message, FALSE), COALESCE(r.state, 'never'), COALESCE(r.error, ''), COALESCE(r.problems_json, '[]'),
			(SELECT MAX(d.finished_at) FROM cloud_reads d WHERE d.cloud_account_id = a.id AND d.state = 'done')
		FROM cloud_accounts a LEFT JOIN cloud_read_settings s ON s.cloud_account_id = a.id
		LEFT JOIN LATERAL (SELECT * FROM cloud_reads WHERE cloud_account_id = a.id ORDER BY id DESC LIMIT 1) r ON TRUE WHERE a.id = ANY(string_to_array($1, ',')::int[])`, joinNumbers(accountIDs(accounts)))
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var item cutAccount
		var missed string
		if err := rows.Scan(&item.ID, &item.Daily, &item.Weekly, &item.State, &item.Problem, &missed, &item.ReadAt); err != nil {
			return nil, err
		}
		for i := range out {
			if out[i].ID == item.ID {
				out[i].Daily, out[i].Weekly, out[i].State, out[i].Problem, out[i].ReadAt = item.Daily, item.Weekly, item.State, item.Problem, item.ReadAt
				if err := json.Unmarshal([]byte(missed), &out[i].Missed); err != nil {
					return nil, err
				}
			}
		}
	}
	return out, rows.Err()
}

// serveCutCost: GET /api/cost/cut, POST /api/cost/cut/read, /ask and /savings/{id}.
func serveCutCost(w http.ResponseWriter, r *http.Request, userID int, parts []string) {
	accounts := listVisibleCostCloudAccounts(userID)
	switch {
	case len(parts) == 0 && r.Method == http.MethodGet:
		serveCutOverview(w, r, userID, accounts)
	case len(parts) == 1 && parts[0] == "read" && r.Method == http.MethodPost:
		startCutRead(w, r, userID, accounts)
	case len(parts) == 1 && parts[0] == "ask" && r.Method == http.MethodPost:
		askAboutCost(w, r, userID, accounts)
	case len(parts) == 2 && parts[0] == "savings":
		serveOneSaving(w, r, userID, accounts, parts[1])
	default:
		writeAPIError(w, r, http.StatusNotFound, "Unknown Cost route.", nil)
	}
}

func serveCutOverview(w http.ResponseWriter, r *http.Request, userID int, accounts []cloudAccountRecord) {
	views, err := loadCutAccounts(userID, accounts)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The accounts could not be loaded.", err)
		return
	}
	now := time.Now().UTC()
	lines, currency, err := loadBill(accountIDs(accounts), now.AddDate(0, 0, -40))
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The bill could not be loaded.", err)
		return
	}
	savings, err := loadSavings(accounts, 0)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The savings could not be loaded.", err)
		return
	}
	others := []string{}
	if err := eachRow(`SELECT DISTINCT currency FROM cloud_bill_days WHERE cloud_account_id = ANY(string_to_array($1, ',')::int[]) AND day >= $2::date AND currency <> $3 ORDER BY 1`, []any{joinNumbers(accountIDs(accounts)), now.AddDate(0, 0, -40).Format(time.DateOnly), currency}, func(scan func(...any) error) error {
		one := ""
		err := scan(&one)
		others = append(others, one)
		return err
	}); err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The bill could not be loaded.", err)
		return
	}
	for i := range savings {
		savings[i].CanApprove = savings[i].PlannedBy != userID && userCanOperateCost(userID, savings[i].projectID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts": views, "bill": summarizeBill(lines, currency, now), "other_currencies": others, "savings": savings,
		"possible_monthly": bestSavings(savings, possibleSaving), "proven_monthly": bestSavings(savings, func(s savingView) *float64 { return s.Proven }),
		"can_operate": userHasCostOperateAnywhere(userID),
	})
}

func startCutRead(w http.ResponseWriter, r *http.Request, userID int, accounts []cloudAccountRecord) {
	var body struct {
		AccountID int  `json:"account_id"`
		Daily     bool `json:"daily"`
		Weekly    bool `json:"weekly_message"`
		Now       bool `json:"now"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
		return
	}
	at := slices.IndexFunc(accounts, func(a cloudAccountRecord) bool { return a.ID == body.AccountID })
	if at < 0 {
		writeAPIError(w, r, http.StatusNotFound, "This account was not found.", nil)
		return
	}
	if !requireCostOperateOnProject(w, r, userID, accounts[at].ProjectID) {
		return
	}
	if !cloudCanBeRead(accounts[at].Provider) {
		writeAPIError(w, r, http.StatusConflict, "This cloud can't be read.", nil)
		return
	}
	_, err := execContext(`INSERT INTO cloud_read_settings (cloud_account_id, daily, weekly_message, updated_by) VALUES ($1,$2,$3,$4) ON CONFLICT (cloud_account_id) DO UPDATE SET daily=$2, weekly_message=$3, updated_by=$4`, body.AccountID, body.Daily, body.Weekly, userID)
	if err == nil && body.Now {
		_, err = execContext(`INSERT INTO cloud_reads (cloud_account_id, created_by) VALUES ($1,$2) ON CONFLICT DO NOTHING`, body.AccountID, userID)
	}
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The read could not be started.", err)
		return
	}
	AppendAuditLog(&userID, "cloud_read_saved", "cloud_account", strconv.Itoa(body.AccountID), fmt.Sprintf("now=%t daily=%t weekly=%t", body.Now, body.Daily, body.Weekly))
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

// savingSteps says which states each action starts from, and where it ends.
var savingSteps = map[string]struct {
	From []string
	To   string
}{
	"plan":    {[]string{"found", "not proven"}, "planned"},
	"approve": {[]string{"planned"}, "approved"},
	"changed": {[]string{"approved"}, "changed"},
	"undo":    {[]string{"changed", "not proven", "proven"}, "found"},
	"dismiss": {[]string{"found", "planned", "approved", "not proven"}, "dismissed"},
	"reopen":  {[]string{"dismissed", "planned", "approved"}, "found"},
}

func serveOneSaving(w http.ResponseWriter, r *http.Request, userID int, accounts []cloudAccountRecord, raw string) {
	id, _ := strconv.Atoi(raw)
	found, err := loadSavings(accounts, id)
	if err != nil || id <= 0 || len(found) != 1 {
		writeAPIError(w, r, http.StatusNotFound, "This saving was not found.", err)
		return
	}
	saving := found[0]
	if r.Method != http.MethodPost {
		writeMethodNotAllowed(w, r)
		return
	}
	var body struct {
		Action string `json:"action"`
		Note   string `json:"note"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		writeAPIError(w, r, http.StatusBadRequest, "The form could not be read.", nil)
		return
	}
	if !requireCostOperateOnProject(w, r, userID, saving.projectID) {
		return
	}
	step, ok := savingSteps[body.Action]
	note := cutText(strings.TrimSpace(body.Note), 1000)
	switch {
	case !ok:
		writeAPIError(w, r, http.StatusBadRequest, "This action is not known.", nil)
		return
	case body.Action == "approve" && saving.PlannedBy == userID:
		writeAPIError(w, r, http.StatusForbidden, "Another person must approve this change.", nil)
		return
	case body.Action == "dismiss" && note == "":
		writeAPIError(w, r, http.StatusBadRequest, "Write why you don't want this saving.", nil)
		return
	}
	// The old state is part of the update, so two people can't take the same step at once.
	result, err := execContext(`UPDATE cloud_savings SET state = $2, note = CASE WHEN $3 <> '' THEN $3 ELSE note END,
			planned_by = CASE WHEN $2 = 'planned' THEN $4 WHEN $2 = 'found' THEN NULL ELSE planned_by END,
			approved_by = CASE WHEN $2 = 'approved' THEN $4 WHEN $2 IN ('found','planned') THEN NULL ELSE approved_by END,
			changed_at = CASE WHEN $2 = 'changed' THEN CURRENT_TIMESTAMP WHEN $2 IN ('found','planned') THEN NULL ELSE changed_at END,
			proven_monthly = CASE WHEN $2 IN ('found','planned') THEN NULL ELSE proven_monthly END, proof = CASE WHEN $2 IN ('found','planned','changed') THEN '' ELSE proof END
		WHERE id = $1 AND state = ANY(string_to_array($5, ',')) AND ($2 <> 'approved' OR planned_by IS DISTINCT FROM $4)`, id, step.To, note, userID, strings.Join(step.From, ","))
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The saving could not be changed.", err)
		return
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		writeAPIError(w, r, http.StatusConflict, "This saving is "+saving.State+", so this step is not possible now.", nil)
		return
	}
	AppendAuditLog(&userID, "cloud_saving_"+body.Action, "cloud_saving", raw, saving.Title+": "+saving.Resource)
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "state": step.To})
}

// ---- questions ----

var amountPattern = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?`)

// onlyKnownNumbers refuses an answer with an amount that is not in the facts. The model never gets to invent one.
func onlyKnownNumbers(answer, facts string) error {
	known := map[string]bool{}
	for _, found := range amountPattern.FindAllString(facts, -1) {
		if value, err := strconv.ParseFloat(strings.ReplaceAll(found, ",", ""), 64); err == nil {
			known[strconv.FormatFloat(value, 'f', 2, 64)] = true
			known[strconv.FormatFloat(math.Round(value), 'f', 2, 64)] = true
		}
	}
	for _, found := range amountPattern.FindAllString(answer, -1) {
		value, err := strconv.ParseFloat(strings.ReplaceAll(found, ",", ""), 64)
		if err != nil || !known[strconv.FormatFloat(value, 'f', 2, 64)] {
			return errors.New("the answer has a number that is not in the facts")
		}
	}
	return nil
}

func askAboutCost(w http.ResponseWriter, r *http.Request, userID int, accounts []cloudAccountRecord) {
	var body struct {
		Question string `json:"question"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || strings.TrimSpace(body.Question) == "" || len(body.Question) > 500 {
		writeAPIError(w, r, http.StatusBadRequest, "Write a question of at most 500 letters.", nil)
		return
	}
	now := time.Now().UTC()
	lines, currency, err := loadBill(accountIDs(accounts), now.AddDate(0, 0, -40))
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The bill could not be loaded.", err)
		return
	}
	savings, err := loadSavings(accounts, 0)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The savings could not be loaded.", err)
		return
	}
	bill := summarizeBill(lines, currency, now)
	if !bill.Known {
		writeJSON(w, http.StatusOK, map[string]any{"answer": "There is no bill yet. Connect an AWS account and read it first.", "note": ""})
		return
	}
	facts := map[string]any{"currency": currency, "from": bill.From, "to": bill.To, "last_30_days": bill.Total, "forecast_this_month": bill.Forecast, "services": firstItems(bill.Services, 15), "unusual": bill.Rises, "possible_saving_a_month": bestSavings(savings, possibleSaving)}
	list := []map[string]any{}
	for _, s := range firstItems(savings, 25) {
		list = append(list, map[string]any{"title": s.Title, "kind": s.Kind, "environment": s.Environment, "monthly": s.Monthly, "state": s.State, "risk": s.Risk})
	}
	facts["savings"] = list
	raw, err := json.Marshal(facts)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The question could not be answered.", err)
		return
	}
	var answer struct {
		Answer string `json:"answer"`
	}
	outcome := askModelForm(aiCost, userID, "cost question", `Answer the question of a person about their cloud bill in at most five sentences. The question is in "data". Give only amounts that stand in "facts", copied exactly. Never add, round or guess amounts. Form: {"answer": "..."}.`,
		facts, []modelData{{Name: "question", Text: body.Question}}, &answer, func() error {
			if strings.TrimSpace(answer.Answer) == "" || len(answer.Answer) > 2000 {
				return errors.New("no answer")
			}
			return onlyKnownNumbers(answer.Answer, string(raw)+" "+body.Question)
		})
	if outcome != assistantOutcomeAnswered {
		answer.Answer = plainCostAnswer(bill, savings)
	}
	writeJSON(w, http.StatusOK, map[string]any{"answer": answer.Answer, "note": aiNote(outcome), "by_ai": outcome == assistantOutcomeAnswered})
}

func firstItems[T any](items []T, most int) []T { return items[:min(len(items), most)] }

func plainCostAnswer(bill billSummary, savings []savingView) string {
	text := fmt.Sprintf("You paid %.2f %s from %s to %s.", bill.Total, bill.Currency, bill.From, bill.To)
	if len(bill.Services) > 0 {
		text += fmt.Sprintf(" %s costs the most: %.2f %s.", bill.Services[0].Name, bill.Services[0].Amount, bill.Currency)
	}
	for _, rise := range firstItems(bill.Rises, 2) {
		text += fmt.Sprintf(" %s was unusual on %s: %.2f instead of about %.2f.", rise.Service, rise.Day, rise.Amount, rise.Usual)
	}
	if possible := bestSavings(savings, possibleSaving); possible > 0 {
		text += fmt.Sprintf(" The savings on this page could take off up to %.2f %s a month.", possible, bill.Currency)
	}
	return text
}

// ---- weekly message ----

// sendWeeklySavings tells the managers once a week what can be saved. It never sends a message without content.
func sendWeeklySavings(now time.Time) {
	rows, cancel, err := queryRowsWithTimeout(`UPDATE cloud_read_settings SET last_message_at = $1 WHERE weekly_message AND (last_message_at IS NULL OR last_message_at < $1::timestamptz - INTERVAL '7 days')
		AND EXISTS (SELECT 1 FROM cloud_reads r WHERE r.cloud_account_id = cloud_read_settings.cloud_account_id AND r.state = 'done') RETURNING cloud_account_id`, now)
	if err != nil {
		log.Printf("[Cloud] the weekly message: %v", err)
		return
	}
	defer cancel()
	defer func() { _ = rows.Close() }()
	ids := []int{}
	for rows.Next() {
		id := 0
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		account, err := getCloudAccountByID(id)
		if err != nil || account == nil {
			continue
		}
		savings, err := loadSavings([]cloudAccountRecord{*account}, 0)
		if err != nil {
			continue
		}
		lines, currency, err := loadBill([]int{id}, now.AddDate(0, 0, -40))
		if err != nil {
			continue
		}
		bill, open := summarizeBill(lines, currency, now), 0
		for _, s := range savings {
			if possibleSaving(s) != nil {
				open++
			}
		}
		if !bill.Known || (open == 0 && len(bill.Rises) == 0) {
			continue
		}
		message := fmt.Sprintf("%s: %s There are %d savings to look at. Open Cost, then Cut my cloud cost.", firstNonEmpty(account.DisplayName, account.AccountID), plainCostAnswer(bill, savings), open)
		if err := dispatchOpsNotification(fmt.Sprintf("cloud-savings|%d|%s", id, now.Format(time.DateOnly)), "cost_recommendation", "Your cloud cost this week", message, nil, &account.ProjectID, maintenanceDevopsManagerIDs(), nil); err != nil {
			log.Printf("[Cloud] the weekly message: %v", err)
		}
	}
}
