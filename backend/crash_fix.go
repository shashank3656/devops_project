package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Why did the container stop, and what is one small change that may help? Fixed rules read the crash record. When the
// record does not say enough, the answer is "Unknown". The cluster is never touched: the change is a pull request or a
// text to copy.

const (
	crashMemory  = "memory"
	crashImage   = "image"
	crashHealth  = "health"
	crashSetting = "setting"
	crashUnknown = "unknown"

	crashStartingFor  = 2 * time.Minute
	crashLongestDelay = 300
)

type crashAdvice struct {
	Kind    string   `json:"kind"`
	Title   string   `json:"title"`
	Why     []string `json:"why"`
	Do      string   `json:"do"`
	Warn    string   `json:"warn"`
	Text    string   `json:"text"`     // to copy
	CanEdit bool     `json:"can_edit"` // a pull request can make this change
	From    string   `json:"from"`
	To      string   `json:"to"`

	keys   []string
	change func(string) (string, error)
}

var (
	memoryPattern      = regexp.MustCompile(`^(\d+(?:\.\d+)?)(Ki|Mi|Gi|k|M|G)?$`)
	missingKeyPattern  = regexp.MustCompile(`(?i)couldn't find key ([A-Za-z0-9._-]+) in (ConfigMap|Secret) (?:[a-z0-9.-]+/)?([a-z0-9.-]+)`)
	missingMapPattern  = regexp.MustCompile(`(?i)(configmap|secret) \\?"([a-z0-9.-]+)\\?" not found`)
	missingVarPattern  = regexp.MustCompile(`(?:KeyError: '|environment variable "?'?|missing (?:required )?(?:env(?:ironment)? (?:var(?:iable)? )?|setting |variable )"?'?)([A-Z][A-Z0-9_]{2,80})\b`)
	imageNamePattern   = regexp.MustCompile(`^[a-z0-9][a-zA-Z0-9._:/@-]{2,280}$`)
	imageProblems      = regexp.MustCompile(`(?i)ImagePullBackOff|ErrImagePull|InvalidImageName|manifest unknown`)
	healthProblems     = regexp.MustCompile(`(?i)(liveness|startup) probe failed`)
	noConfigProblems   = regexp.MustCompile(`(?i)CreateContainerConfigError`)
	outOfMemoryProblem = regexp.MustCompile(`(?i)OOMKill`)
)

func memoryBytes(value string) (float64, string) {
	m := memoryPattern.FindStringSubmatch(strings.TrimSpace(value))
	if m == nil {
		return 0, ""
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, ""
	}
	return n * map[string]float64{"": 1, "Ki": 1 << 10, "Mi": 1 << 20, "Gi": 1 << 30, "k": 1e3, "M": 1e6, "G": 1e9}[m[2]], m[2]
}

// moreMemory adds half, rounded up to 64 MiB, and never more than double.
func moreMemory(limit string) string {
	bytes, _ := memoryBytes(limit)
	if bytes <= 0 {
		return ""
	}
	const step = 64 << 20
	want := (int64(bytes*1.5) + step - 1) / step * step
	want = min(want, int64(bytes*2))
	if want%(1<<20) != 0 {
		return strconv.FormatInt(want/(1<<10), 10) + "Ki"
	}
	return strconv.FormatInt(want/(1<<20), 10) + "Mi"
}

// memoryLimit reads the limit of a container, whether the record holds one container or all of them.
func memoryLimit(raw, container string) string {
	var one struct {
		Limits map[string]any `json:"limits"`
	}
	if json.Unmarshal([]byte(raw), &one) == nil && one.Limits["memory"] != nil {
		return fmt.Sprint(one.Limits["memory"])
	}
	var many map[string]struct {
		Limits map[string]any `json:"limits"`
	}
	if json.Unmarshal([]byte(raw), &many) == nil && many[container].Limits["memory"] != nil {
		return fmt.Sprint(many[container].Limits["memory"])
	}
	return ""
}

// imageIn finds the name of the image in a status, at any depth.
func imageIn(raw string) string {
	var status any
	if json.Unmarshal([]byte(raw), &status) != nil {
		return ""
	}
	var walk func(any) string
	walk = func(value any) string {
		switch v := value.(type) {
		case map[string]any:
			if name, ok := v["image"].(string); ok && imageNamePattern.MatchString(name) {
				return name
			}
			for _, inner := range v {
				if name := walk(inner); name != "" {
					return name
				}
			}
		case []any:
			for _, inner := range v {
				if name := walk(inner); name != "" {
					return name
				}
			}
		}
		return ""
	}
	return walk(status)
}

func crashTime(value string) time.Time { return parseFlexibleTime(value) }

// adviseCrash reads one crash and the crashes of the same container before it, newest first.
func adviseCrash(item k8sFailureRecord, earlier []k8sFailureRecord) crashAdvice {
	seen := []string{item.ExitReason, item.StatusJSON}
	for _, e := range item.Evidence {
		seen = append(seen, e.Snippet)
	}
	text := strings.Join(seen, "\n")
	container := firstNonEmpty(item.ContainerName, "this container")
	missing := missingKeyPattern.FindStringSubmatch(text)
	noMap := missingMapPattern.FindStringSubmatch(text)
	noVar := missingVarPattern.FindStringSubmatch(text)
	snippet := func(lines ...string) string {
		return "containers:\n  - name: " + container + "\n" + strings.Join(lines, "\n")
	}
	switch {
	case outOfMemoryProblem.MatchString(text):
		out := crashAdvice{Kind: crashMemory, Title: "It ran out of memory", Why: []string{"Kubernetes stopped " + container + " because it used more memory than its limit."},
			Warn: "If the memory use grows all the time, more memory only delays the next crash. Then look for a leak."}
		limit := memoryLimit(item.ResourcesJSON, item.ContainerName)
		size, _ := memoryBytes(limit)
		if size <= 0 {
			out.Do = "The limit is unknown, so we can't suggest a new one. Look it up in the file of " + firstNonEmpty(item.Workload, "this workload") + "."
			return out
		}
		out.Why = append(out.Why, "The limit was "+limit+".")
		for _, e := range earlier {
			if old, _ := memoryBytes(memoryLimit(e.ResourcesJSON, e.ContainerName)); old > 0 && old < size && outOfMemoryProblem.MatchString(e.ExitReason+e.StatusJSON) {
				out.Why = append(out.Why, "It ran out of memory before with a smaller limit too.")
				out.Warn = "More memory did not help last time. Look for a leak before you raise the limit again."
				break
			}
		}
		out.From, out.To, out.CanEdit = limit, moreMemory(limit), true
		out.Do = "Raise the memory limit from " + out.From + " to " + out.To + "."
		out.keys = []string{"resources", "limits", "memory"}
		out.Text = snippet("    resources:", "      limits:", "        memory: "+out.To)
		return out
	case imageProblems.MatchString(text):
		out := crashAdvice{Kind: crashImage, Title: "The image was not found", Why: []string{"Kubernetes could not download the image of " + container + "."}, Warn: "Check first that the new image was built and that the cluster may read the registry."}
		bad := imageIn(item.StatusJSON)
		for _, e := range earlier {
			// A container that has started had its image.
			if good := imageIn(e.StatusJSON); good != "" && good != bad && strings.TrimSpace(e.StartedAt) != "" && !imageProblems.MatchString(e.ExitReason+e.StatusJSON) {
				out.From, out.To = bad, good
				break
			}
		}
		if out.To == "" || bad == "" {
			out.From, out.To = bad, ""
			out.Do = "The last image that worked is unknown. Check the name and the version of the image."
			return out
		}
		out.Why = append(out.Why, "The last image that started here was "+out.To+".")
		out.Do, out.CanEdit, out.keys = "Go back to "+out.To+" until the new image is there.", true, []string{"image"}
		out.Text = snippet("    image: " + out.To)
		return out
	case noConfigProblems.MatchString(text) || missing != nil || noMap != nil || noVar != nil:
		out := crashAdvice{Kind: crashSetting, Title: "A setting is missing", Why: []string{}, Do: "The name of the setting is unknown. Look at the events of the pod."}
		switch {
		case missing != nil:
			kind := map[string]string{"configmap": "ConfigMap", "secret": "Secret"}[strings.ToLower(missing[2])]
			out.Why = append(out.Why, fmt.Sprintf("%s has no key %s.", kind+" "+missing[3], missing[1]))
			out.Do = fmt.Sprintf("Add the key %s to the %s %s.", missing[1], kind, missing[3])
			out.Text = missing[1]
		case noMap != nil:
			kind := map[string]string{"configmap": "ConfigMap", "secret": "Secret"}[strings.ToLower(noMap[1])]
			out.Why = append(out.Why, fmt.Sprintf("The %s %s does not exist.", kind, noMap[2]))
			out.Do = fmt.Sprintf("Make the %s %s in the namespace %s.", kind, noMap[2], firstNonEmpty(item.Namespace, "of this pod"))
			out.Text = noMap[2]
		case noVar != nil:
			out.Why = append(out.Why, "The application asked for "+noVar[1]+" and did not find it.")
			out.Do = "Set " + noVar[1] + " for " + container + "."
			out.Text = noVar[1]
		}
		out.Warn = "We never see or suggest the value, only the name."
		return out
	case healthProblems.MatchString(text):
		out := crashAdvice{Kind: crashHealth, Title: "The health check failed", Why: []string{"Kubernetes restarted " + container + " because its health check got no good answer."}}
		start, end := crashTime(item.StartedAt), crashTime(item.FinishedAt)
		if start.IsZero() || !end.After(start) {
			out.Do = "How long it ran is unknown, so we can't tell a slow start from a real problem. Look at its log."
			return out
		}
		ran := end.Sub(start).Round(time.Second)
		if ran > crashStartingFor {
			out.Why = append(out.Why, "It had run for "+ran.String()+", so it was not starting any more.")
			out.Do = "More time to start will not help. Look at its log for the time of the restart."
			return out
		}
		out.Why = append(out.Why, "It had run for only "+ran.String()+", so it may still have been starting.")
		out.Do, out.CanEdit = "Give it more time before the first health check.", true
		out.Warn = "If it never starts, more time will not help. Look at its log."
		out.keys = []string{"livenessProbe", "initialDelaySeconds"}
		out.Text = snippet("    livenessProbe:", "      initialDelaySeconds: "+strconv.Itoa(min(crashLongestDelay, max(30, int(ran.Seconds())*2))))
		return out
	}
	return crashAdvice{Kind: crashUnknown, Title: "Unknown", Why: []string{"The record does not show one of the reasons that we know."}, Do: "Look at the log and the events below."}
}

// newValue changes the value in the file, when the file still has the value of the crash.
func (a crashAdvice) newValue(old string) (string, error) {
	if a.Kind == crashHealth {
		seconds, err := strconv.Atoi(old)
		if err != nil || seconds < 0 {
			return "", errors.New("The start time in the file is not a plain number.")
		}
		if seconds >= crashLongestDelay {
			return "", errors.New("The file already waits " + old + " seconds. Look at the log of the container.")
		}
		return strconv.Itoa(min(crashLongestDelay, max(30, seconds*2))), nil
	}
	same := old == a.From
	if a.Kind == crashMemory {
		x, _ := memoryBytes(old)
		y, _ := memoryBytes(a.From)
		same = x > 0 && x == y
	}
	if !same {
		return "", fmt.Errorf("The file says %s, but the crashed container had %s. Somebody may have changed it already.", old, a.From)
	}
	return a.To, nil
}

// loadCrash reads a crash that this person may see, and the earlier and later ones of the same container.
func loadCrash(userID, id int) (item k8sFailureRecord, earlier, later []k8sFailureRecord, err error) {
	item, err = getK8sFailureRecord(id)
	if err != nil || !userCanAccessK8sFailureProject(userID, item.ProjectID) {
		return item, nil, nil, refuse(http.StatusNotFound, "This crash was not found.")
	}
	all, err := listK8sFailureRecords(map[string]string{"project_id": strconv.Itoa(item.ProjectID), "environment": item.Environment, "service": item.Workload})
	if err != nil {
		return item, nil, nil, err
	}
	at := crashTime(item.OccurredAt)
	for _, one := range all {
		if one.ID == item.ID || one.Workload != item.Workload || one.ContainerName != item.ContainerName || one.Namespace != item.Namespace {
			continue
		}
		if crashTime(one.OccurredAt).After(at) {
			later = append(later, one)
		} else {
			earlier = append(earlier, one)
		}
	}
	return item, earlier, later, nil
}

func crashWork(userID, id int) (codeWork, error) {
	item, earlier, _, err := loadCrash(userID, id)
	if err != nil {
		return codeWork{}, err
	}
	advice := adviseCrash(item, earlier)
	if !advice.CanEdit || item.Workload == "" || item.ContainerName == "" {
		return codeWork{}, refuse(http.StatusConflict, "We don't know one safe change for this crash.")
	}
	return codeWork{Source: helperCrash, SourceID: crashPlace(item, advice.Kind), ProjectID: item.ProjectID, Environment: item.Environment, Choice: "pull_request",
		Title: item.Workload + ": " + strings.ToLower(advice.Do[:1]) + strings.TrimSuffix(advice.Do[1:], "."), Reason: advice.Title + ". " + strings.Join(advice.Why, " ") + "\n\n" + advice.Do + " " + advice.Warn,
		Link: "/k8s-failures/" + strconv.Itoa(id), Hints: []string{item.Workload, item.Environment, "deploy"},
		Edit: oneFile(func(content string) (string, error) {
			return changeContainerValue(content, item.Workload, item.ContainerName, advice.keys, advice.newValue)
		})}, nil
}

// crashPlace names one problem of one container, so the same crash does not get two pull requests.
func crashPlace(item k8sFailureRecord, kind string) string {
	return strings.Join([]string{item.Environment, item.Namespace, item.Workload, item.ContainerName, kind}, "/")
}

func serveCrashFix(w http.ResponseWriter, r *http.Request, userID, id int) {
	if r.Method != http.MethodGet {
		writeMethodNotAllowed(w, r, http.MethodGet)
		return
	}
	item, earlier, later, err := loadCrash(userID, id)
	if err != nil {
		writeRefusal(w, r, err, "The crash could not be loaded.")
		return
	}
	advice := adviseCrash(item, earlier)
	place := crashPlace(item, advice.Kind)
	changes, err := readCodeChanges(`project_id = $1 AND source = $2 AND source_id = $3 AND state <> 'failed'`, item.ProjectID, helperCrash, place)
	if err != nil {
		writeAPIError(w, r, http.StatusInternalServerError, "The pull requests could not be loaded.", err)
		return
	}
	answer := map[string]any{"status": "ok", "advice": advice, "place": place, "project_id": item.ProjectID}
	for _, c := range changes {
		if c.State == changeMerged && c.Merged != nil {
			answer["after"] = afterCrashFix(append(later, item), advice.Kind, *c.Merged, time.Now())
			break
		}
	}
	_ = writeJSONResponse(w, http.StatusOK, answer)
}

type crashAfter struct {
	Again int    `json:"again"`
	Words string `json:"words"`
}

// afterCrashFix says whether the same crash came back after the change was merged.
func afterCrashFix(crashes []k8sFailureRecord, kind string, merged, now time.Time) crashAfter {
	again := 0
	for _, c := range crashes {
		if crashTime(c.OccurredAt).After(merged) && adviseCrash(c, nil).Kind == kind {
			again++
		}
	}
	if again > 0 {
		return crashAfter{again, "It crashed for the same reason " + countOf(again, "time", "times") + " since the change was merged. The new version may not be running yet."}
	}
	if hours := int(now.Sub(merged).Hours()); hours >= 24 {
		return crashAfter{0, "This crash has not come back in the " + countOf(hours/24, "day", "days") + " since the change was merged."}
	}
	return crashAfter{0, "The change was merged less than a day ago. This crash has not come back so far."}
}
