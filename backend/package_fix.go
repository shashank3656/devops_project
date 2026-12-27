package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Updates one npm package that the application asks for itself. Only the version, the address and the checksum change.
// When the new version needs other packages than the old one, npm must do the work, so nothing is changed here.

type npmVersion struct {
	Version      string            `json:"version"`
	Dependencies map[string]string `json:"dependencies"`
	Peers        map[string]string `json:"peerDependencies"`
	Optional     map[string]string `json:"optionalDependencies"`
	Engines      map[string]string `json:"engines"`
	Dist         struct {
		Tarball   string `json:"tarball"`
		Integrity string `json:"integrity"`
	} `json:"dist"`
}

type npmLocked struct {
	Version         string            `json:"version"`
	Resolved        string            `json:"resolved"`
	Integrity       string            `json:"integrity"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
	Peers           map[string]string `json:"peerDependencies"`
	Optional        map[string]string `json:"optionalDependencies"`
	Engines         map[string]string `json:"engines"`
}

var (
	npmNamePattern    = regexp.MustCompile(`^(?:@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*$`)
	npmVersionPattern = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)$`)
	npmRangePattern   = regexp.MustCompile(`^([\^~]|>=)?(\d+\.\d+\.\d+)$`)
	npmRegistry       = "https://registry.npmjs.org"
)

const npmLetNpmDoIt = " Run npm update on your computer."

// readNpmVersion is replaceable in tests.
var readNpmVersion = func(ctx context.Context, name, version string) (npmVersion, error) {
	out := npmVersion{}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, npmRegistry+"/"+url.PathEscape(name)+"/"+url.PathEscape(version), nil)
	if err != nil {
		return out, err
	}
	res, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return out, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return out, fmt.Errorf("the registry answered %d", res.StatusCode)
	}
	return out, json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out)
}

func npmParts(version string) (out [3]int, ok bool) {
	m := npmVersionPattern.FindStringSubmatch(version)
	if m == nil {
		return out, false
	}
	for i := range out {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// npmFits answers only for simple ranges. Everything else does not fit, so nothing is changed.
func npmFits(wanted, version string) bool {
	if wanted == "*" {
		return true
	}
	m := npmRangePattern.FindStringSubmatch(strings.TrimSpace(wanted))
	if m == nil {
		return false
	}
	low, a := npmParts(m[2])
	have, b := npmParts(version)
	if !a || !b || have[0] < low[0] || have[0] == low[0] && (have[1] < low[1] || have[1] == low[1] && have[2] < low[2]) {
		return false
	}
	switch m[1] {
	case ">=":
		return true
	case "~":
		return have[0] == low[0] && have[1] == low[1]
	case "^":
		return have[0] == low[0] && (low[0] > 0 || have[1] == low[1] && (low[1] > 0 || have[2] == low[2]))
	}
	return have == low
}

func sameNeeds(a, b map[string]string) bool {
	return len(a) == 0 && len(b) == 0 || reflect.DeepEqual(a, b)
}

// replaceJSONLine changes "key": "old" on one line inside a part of the text. It must stand there exactly once.
func replaceJSONLine(text, key, from, to string) (string, error) {
	old, fresh := fmt.Sprintf("%q: %q", key, from), fmt.Sprintf("%q: %q", key, to)
	if strings.Count(text, old) != 1 {
		return "", fmt.Errorf("The line of %s is not written in the usual way."+npmLetNpmDoIt, key)
	}
	return strings.Replace(text, old, fresh, 1), nil
}

// updateNpmFiles changes package.json and package-lock.json together.
func updateNpmFiles(manifest, lock, name, version string, fresh npmVersion) (string, string, error) {
	var asked struct {
		Dependencies map[string]string `json:"dependencies"`
		Dev          map[string]string `json:"devDependencies"`
		Overrides    any               `json:"overrides"`
	}
	var locked struct {
		Version  int                  `json:"lockfileVersion"`
		Packages map[string]npmLocked `json:"packages"`
	}
	if json.Unmarshal([]byte(manifest), &asked) != nil || json.Unmarshal([]byte(lock), &locked) != nil {
		return "", "", errors.New("The package files could not be read.")
	}
	wanted, dev := asked.Dependencies[name], asked.Dev[name]
	place := "node_modules/" + name
	now, there := locked.Packages[place]
	m := npmRangePattern.FindStringSubmatch(firstNonEmpty(wanted, dev))
	switch {
	case locked.Version != 3:
		return "", "", errors.New("The lock file has an older format." + npmLetNpmDoIt)
	case asked.Overrides != nil:
		return "", "", errors.New("The application overrides versions of packages, so npm must decide." + npmLetNpmDoIt)
	case wanted != "" && dev != "" || m == nil || m[1] == ">=":
		return "", "", errors.New("package.json does not ask for this package with a simple version." + npmLetNpmDoIt)
	case !there || now.Resolved == "" || now.Integrity == "":
		return "", "", errors.New("The lock file does not hold this package in the usual way." + npmLetNpmDoIt)
	case fresh.Version != version || !strings.HasPrefix(fresh.Dist.Tarball, npmRegistry+"/") || !strings.HasPrefix(now.Resolved, npmRegistry+"/") || !strings.HasPrefix(fresh.Dist.Integrity, "sha512-"):
		return "", "", errors.New("The package does not come from the public registry, or it has no checksum there." + npmLetNpmDoIt)
	case !sameNeeds(now.Dependencies, fresh.Dependencies) || !sameNeeds(now.Peers, fresh.Peers) || !sameNeeds(now.Optional, fresh.Optional) || !sameNeeds(now.Engines, fresh.Engines):
		return "", "", errors.New("The new version needs other packages than the old one, so npm must do this." + npmLetNpmDoIt)
	}
	for at, p := range locked.Packages {
		if at == "" {
			continue
		}
		if at != place && strings.HasSuffix(at, "/"+place) {
			return "", "", errors.New("Another package brings its own copy of this one, so one update is not enough." + npmLetNpmDoIt)
		}
		for _, needs := range []map[string]string{p.Dependencies, p.Peers, p.Optional} {
			if want, ok := needs[name]; ok && !npmFits(want, version) {
				return "", "", fmt.Errorf("%s may not work with the new version."+npmLetNpmDoIt, strings.TrimPrefix(at, "node_modules/"))
			}
		}
	}
	old := m[0]
	next := m[1] + version
	newManifest, err := replaceJSONLine(manifest, name, old, next)
	if err != nil {
		return "", "", err
	}
	// The lock file repeats package.json in its first part, and has one part for each package.
	head, rest, ok := strings.Cut(lock, `"node_modules/`)
	if !ok {
		return "", "", errors.New("The lock file is not written in the usual way." + npmLetNpmDoIt)
	}
	if head, err = replaceJSONLine(head, name, old, next); err != nil {
		return "", "", err
	}
	rest = `"node_modules/` + rest
	from := strings.Index(rest, fmt.Sprintf("%q: {", place))
	if from < 0 {
		return "", "", errors.New("The lock file is not written in the usual way." + npmLetNpmDoIt)
	}
	length := strings.Index(rest[from+1:], `"node_modules/`)
	if length < 0 {
		length = len(rest) - from - 1
	}
	part := rest[from : from+1+length]
	for _, c := range []valueChange{{"version", now.Version, version}, {"resolved", now.Resolved, fresh.Dist.Tarball}, {"integrity", now.Integrity, fresh.Dist.Integrity}} {
		if part, err = replaceJSONLine(part, c.Key, c.From, c.To); err != nil {
			return "", "", err
		}
	}
	return newManifest, head + rest[:from] + part + rest[from+1+length:], nil
}

func packageWork(ctx context.Context, userID, problemID int) (codeWork, error) {
	p, err := loadProblem(userID, problemID)
	if err != nil {
		return codeWork{}, refuse(http.StatusNotFound, "This problem was not found.")
	}
	if p.RepoID <= 0 {
		return codeWork{}, refuse(http.StatusConflict, "The repository of this problem is not known.")
	}
	if reason := packageRefusal(p); reason != "" {
		return codeWork{}, refuse(http.StatusConflict, reason)
	}
	fresh, err := readNpmVersion(ctx, p.Package, p.FixedIn)
	if err != nil {
		return codeWork{}, refuse(http.StatusBadGateway, "The public npm registry did not answer. Try again.")
	}
	folder := path.Dir(p.File)
	manifest, lock := path.Join(folder, "package.json"), path.Join(folder, "package-lock.json")
	return codeWork{Source: helperPackage, SourceID: manifest + " " + p.Package, ProjectID: p.ProjectID, RepoID: p.RepoID, Choice: "pull_request",
		Title: "Update " + p.Package + " to " + p.FixedIn, Reason: p.Title + "\n\nVersion " + p.FixedIn + " fixes it. The new version needs the same other packages as the old one. Let your tests run before you merge.",
		Link: "/security/check/problem?id=" + strconv.Itoa(p.ID), Hints: []string{manifest, lock}, Together: true,
		Edit: func(files map[string]string) (map[string]string, error) {
			a, b, err := updateNpmFiles(files[manifest], files[lock], p.Package, p.FixedIn, fresh)
			return map[string]string{manifest: a, lock: b}, err
		}}, nil
}

// packageRefusal says why no pull request can be made for a problem. Empty means that it can be tried.
func packageRefusal(p problemView) string {
	switch {
	case p.Package == "" || path.Base(p.File) != "package-lock.json":
		return "This works only for npm packages with a package-lock.json."
	case !npmNamePattern.MatchString(p.Package) || !npmVersionPattern.MatchString(p.FixedIn):
		return "No simple fixed version is known yet."
	case !p.Direct:
		return "Another package brings this one. Update that package."
	case p.Status == vulnLifeFixed:
		return "This problem is already fixed."
	}
	return ""
}
