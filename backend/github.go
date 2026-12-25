package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/google/go-github/v61/github"
	"golang.org/x/oauth2"
)

// CheckGitHubConnectivity returns true if GitHub token is set and API is reachable
func CheckGitHubConnectivity() (ok bool, err error) {
	if GitHubToken == "" {
		return false, nil
	}
	ctx := context.Background()
	ts := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: GitHubToken})
	tc := gitHubHTTPClient(ctx, ts)
	client := github.NewClient(tc)
	_, _, err = client.Repositories.Get(ctx, GitHubOwner, GitHubRepo)
	if err != nil {
		return false, err
	}
	return true, nil
}

func CreateGitHubPR(branchName, filePath string, content []byte, applicationID string) (string, error) {
	return createGitHubPROn(defaultGitHubRepoIdentity(), branchName, filePath, content, applicationID)
}

func createGitHubPROn(identity gitHubRepoIdentity, branchName, filePath string, content []byte, applicationID string) (string, error) {
	ctx := context.Background()
	owner, repo, base := writeCoords(identity)

	if GitHubToken == "" {
		return "", fmt.Errorf("GITHUB_TOKEN environment variable is required")
	}

	if applicationID != "" {
		normalizedContent, err := ensureRequestContentApplicationID(content, applicationID)
		if err != nil {
			return "", fmt.Errorf("failed to normalize request content: %w", err)
		}
		content = normalizedContent
	}

	// Create authenticated GitHub client using token
	ts := oauth2.StaticTokenSource(
		&oauth2.Token{AccessToken: GitHubToken},
	)
	tc := gitHubHTTPClient(ctx, ts)
	client := github.NewClient(tc)

	title, bodyStr := buildInfrastructurePRTitleAndBody(branchName, filePath, applicationID)
	bundleFiles, err := buildBundledRequestFiles(filePath, content)
	if err != nil {
		return "", fmt.Errorf("failed to build bundled request files: %w", err)
	}
	if len(bundleFiles) > 0 {
		return createGitHubPRWithFilesOn(identity, branchName, bundleFiles, title, bodyStr)
	}

	// 1. Get base branch
	baseRef, _, err := client.Git.GetRef(
		ctx, owner, repo, "refs/heads/"+base,
	)
	if err != nil {
		return "", fmt.Errorf("failed to get base branch: %w", err)
	}

	// 2. Check if branch already exists
	branchRef := "refs/heads/" + branchName
	_, _, branchErr := client.Git.GetRef(ctx, owner, repo, branchRef)

	if branchErr == nil {
		// Branch exists, we'll update it
		log.Printf("Branch %s already exists, updating it", branchName)
		AppendGitHubLog("branch_exists", fmt.Sprintf("Branch %s already exists, updating it", branchName), branchName)
	} else {
		// Branch doesn't exist, create new branch
		newRef := &github.Reference{
			Ref: github.String(branchRef),
			Object: &github.GitObject{
				SHA: baseRef.Object.SHA,
			},
		}
		_, _, err = client.Git.CreateRef(ctx, owner, repo, newRef)
		if err != nil {
			return "", fmt.Errorf("failed to create branch: %w", err)
		}
		log.Printf("Created new branch: %s", branchName)
		AppendGitHubLog("branch_created", fmt.Sprintf("Created new branch: %s", branchName), branchName)
	}

	// 3. Check if file already exists to determine if we should create or update
	fileContent, _, _, err := client.Repositories.GetContents(
		ctx, owner, repo, filePath, &github.RepositoryContentGetOptions{
			Ref: branchName,
		},
	)

	var sha *string
	if err == nil && fileContent != nil {
		// File exists, get its SHA for update
		sha = fileContent.SHA
		log.Printf("File %s exists, will update it", filePath)
		AppendGitHubLog("file_update", fmt.Sprintf("File %s exists, updating it", filePath), filePath)
	} else {
		log.Printf("File %s does not exist, will create it", filePath)
		AppendGitHubLog("file_create", fmt.Sprintf("File %s does not exist, creating it", filePath), filePath)
	}

	mergedContent := content
	if sha != nil {
		mergedContent, err = maybeMergeGitHubRequestContent(filePath, fileContent, content)
		if err != nil {
			return "", fmt.Errorf("failed to prepare request content: %w", err)
		}
	}

	// 4. Create or update file
	opts := &github.RepositoryContentFileOptions{
		Message: github.String(fmt.Sprintf("Add/Update infra config: %s", filePath)),
		Content: mergedContent,
		Branch:  github.String(branchName),
	}
	if sha != nil {
		opts.SHA = sha
	}

	_, _, err = client.Repositories.CreateFile(
		ctx, owner, repo, filePath, opts,
	)
	if err != nil {
		return "", fmt.Errorf("failed to create/update file: %w", err)
	}

	// 5. Check if PR already exists for this branch
	prs, _, err := client.PullRequests.List(ctx, owner, repo, &github.PullRequestListOptions{
		State: "open",
		Head:  fmt.Sprintf("%s:%s", owner, branchName),
		Base:  base,
	})
	if err != nil {
		return "", fmt.Errorf("failed to check existing PRs: %w", err)
	}

	// If PR exists, return its URL
	if len(prs) > 0 {
		log.Printf("PR already exists for branch %s, returning existing PR", branchName)
		AppendGitHubLog("pr_exists", fmt.Sprintf("PR already exists for branch %s", branchName), prs[0].GetHTMLURL())
		return prs[0].GetHTMLURL(), nil
	}

	// 6. Create new PR
	pr := &github.NewPullRequest{
		Title: github.String(title),
		Head:  github.String(branchName),
		Base:  github.String(base),
		Body:  github.String(bodyStr),
	}

	createdPR, _, err := client.PullRequests.Create(
		ctx, owner, repo, pr,
	)
	if err != nil {
		return "", fmt.Errorf("failed to create PR: %w", err)
	}

	log.Printf("Created PR #%d: %s", createdPR.GetNumber(), createdPR.GetHTMLURL())
	AppendGitHubLog("pr_created", fmt.Sprintf("Created PR #%d: %s", createdPR.GetNumber(), createdPR.GetHTMLURL()), createdPR.GetHTMLURL())
	return createdPR.GetHTMLURL(), nil
}

func buildInfrastructurePRTitleAndBody(branchName, filePath, applicationID string) (string, string) {
	team := extractTeamFromBranch(branchName)
	env := extractEnvFromBranch(branchName)
	service := extractServiceFromBranch(branchName)
	cloud := extractCloudFromBranch(branchName)
	subject := firstNonEmpty(service, cloud, "infrastructure")
	envLabel := firstNonEmpty(env, "unknown")
	bodyStr := fmt.Sprintf("Auto-generated infrastructure request\n\n**Team:** %s\n**Environment:** %s\n**File:** %s",
		team, envLabel, filePath)
	if applicationID != "" {
		bodyStr = fmt.Sprintf("Auto-generated infrastructure request\n\n**Application ID:** %s\n**Team:** %s\n**Environment:** %s\n**File:** %s",
			applicationID, team, envLabel, filePath)
	}
	// Human title: service + single env. Application ID stays in the body, not as the subject.
	title := fmt.Sprintf("Onboard %s in %s", subject, envLabel)
	if applicationID != "" {
		title = fmt.Sprintf("Onboard %s in %s [%s]", subject, envLabel, applicationID)
	}
	return title, bodyStr
}

func ensureRequestContentApplicationID(content []byte, applicationID string) ([]byte, error) {
	if strings.TrimSpace(applicationID) == "" || len(content) == 0 {
		return content, nil
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(content, &payload); err != nil {
		return content, nil
	}
	ensureRequestPayloadApplicationID(payload, applicationID)
	return json.MarshalIndent(payload, "", "  ")
}

func ensureRequestConfigApplicationID(config string, applicationID string) string {
	if strings.TrimSpace(config) == "" || strings.TrimSpace(applicationID) == "" {
		return config
	}

	updated, err := ensureRequestContentApplicationID([]byte(config), applicationID)
	if err != nil {
		return config
	}
	return string(updated)
}

func ensureRequestPayloadApplicationID(payload map[string]interface{}, applicationID string) {
	if payload == nil || strings.TrimSpace(applicationID) == "" {
		return
	}

	payload["application_id"] = applicationID
	config := extractRequestConfigMap(payload)
	if len(config) > 0 {
		config["application_id"] = applicationID
		payload["config"] = config
	}
}

var storageBucketConfigFields = []string{
	"bucket_name",
	"region",
	"storage_class",
	"soft_delete_policy",
	"versioning_enabled",
	"bucket_retention_policy_enabled",
	"object_retention_enabled",
	"encryption_type",
	"kms_key_name",
}

func maybeMergeGitHubRequestContent(filePath string, existingFile *github.RepositoryContent, content []byte) ([]byte, error) {
	if existingFile == nil || !strings.HasSuffix(strings.ToLower(strings.TrimSpace(filePath)), "request.json") {
		return content, nil
	}

	existingContent, err := existingFile.GetContent()
	if err != nil {
		return nil, fmt.Errorf("decode existing request.json: %w", err)
	}
	if strings.TrimSpace(existingContent) == "" {
		return content, nil
	}

	return mergeStorageBucketRequestContent([]byte(existingContent), content)
}

func buildBundledRequestFiles(baseFilePath string, content []byte) (map[string][]byte, error) {
	var payload map[string]interface{}
	if err := json.Unmarshal(content, &payload); err != nil {
		return nil, nil
	}

	entries, err := extractServiceBundleEntriesFromPayload(payload)
	if err != nil || len(entries) == 0 {
		return nil, err
	}

	projectPathKey, teamPathKey, fallbackEnv, requestPathKey, err := splitRequestFileScope(baseFilePath)
	if err != nil {
		return nil, err
	}
	if env := strings.TrimSpace(stringValue(payload["env"])); env != "" {
		fallbackEnv = env
	}

	groupedEntries := make(map[string][]ServiceBundleEntry)
	for _, entry := range entries {
		groupEnv := bundleEntryEnvironment(entry, fallbackEnv)
		groupPath := fmt.Sprintf(
			"project/%s/%s/%s/envs/%s/%s/%s/request.json",
			projectPathKey,
			teamPathKey,
			normalizePathSegment(entry.Cloud, "cloud"),
			normalizePathSegment(groupEnv, "env"),
			normalizePathSegment(normalizeRequestServicePathKey(entry.Cloud, entry.Service), "service"),
			normalizePathSegment(requestPathKey, "request"),
		)
		groupedEntries[groupPath] = append(groupedEntries[groupPath], entry)
	}

	files := make(map[string][]byte, len(groupedEntries))
	for path, group := range groupedEntries {
		groupPayload, err := buildGroupedRequestPayload(payload, group, bundleEntryEnvironment(group[0], fallbackEnv))
		if err != nil {
			return nil, err
		}
		groupContent, err := json.MarshalIndent(groupPayload, "", "  ")
		if err != nil {
			return nil, err
		}
		files[path] = groupContent
	}

	return files, nil
}

func splitRequestFileScope(filePath string) (projectPathKey, teamPathKey, fallbackEnv, requestPathKey string, err error) {
	parts := strings.Split(strings.TrimSpace(filePath), "/")
	if len(parts) >= 9 && parts[0] == "project" && parts[4] == "envs" {
		return parts[1], parts[2], parts[5], parts[7], nil
	}
	if len(parts) >= 8 && parts[0] == "project" && parts[4] == "envs" {
		return parts[1], parts[2], parts[5], "request", nil
	}
	return "", "", "", "", fmt.Errorf("invalid request file path: %s", filePath)
}

func buildGroupedRequestPayload(basePayload map[string]interface{}, entries []ServiceBundleEntry, env string) (map[string]interface{}, error) {
	groupPayload, err := deepCloneJSONMap(basePayload)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return groupPayload, nil
	}

	primary := entries[0]
	groupPayload["env"] = env
	groupPayload["cloud"] = primary.Cloud
	groupPayload["service"] = primary.Service

	config := cloneJSONMap(extractRequestConfigMap(groupPayload))
	delete(config, "bundle_mode")
	delete(config, "bundle_summary")
	delete(config, "service_bundle")
	delete(config, "env")

	if normalizeStorageBucketServiceKey(primary.Service) == "cloud-storage" {
		if len(entries) == 1 {
			for key, value := range cloneJSONMap(entries[0].Config) {
				if key == "env" {
					continue
				}
				config[key] = value
			}
		} else {
			for _, field := range storageBucketConfigFields {
				delete(config, field)
			}
			buckets := make([]map[string]interface{}, 0, len(entries))
			for _, entry := range entries {
				if bucketEntry, ok := storageBucketEntryFromConfig(entry.Config); ok {
					buckets = append(buckets, bucketEntry)
				}
			}
			config["buckets"] = buckets
			config["bucket_count"] = len(buckets)
		}
		groupPayload["config"] = config
		return groupPayload, nil
	}

	if len(entries) == 1 {
		for key, value := range cloneJSONMap(entries[0].Config) {
			if key == "env" {
				continue
			}
			config[key] = value
		}
		groupPayload["config"] = config
		return groupPayload, nil
	}

	groupConfigEntries := make([]ServiceBundleEntry, 0, len(entries))
	for _, entry := range entries {
		cloned := entry
		cloned.Config = cloneJSONMap(entry.Config)
		delete(cloned.Config, "env")
		groupConfigEntries = append(groupConfigEntries, cloned)
	}
	config["service_bundle"] = groupConfigEntries
	groupPayload["config"] = config
	if _, err := canonicalizeRequestBundlePayload(groupPayload); err != nil {
		return nil, err
	}
	return groupPayload, nil
}

func deepCloneJSONMap(source map[string]interface{}) (map[string]interface{}, error) {
	if source == nil {
		return map[string]interface{}{}, nil
	}
	bytes, err := json.Marshal(source)
	if err != nil {
		return nil, err
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(bytes, &decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

func mergeStorageBucketRequestContent(existingContent, newContent []byte) ([]byte, error) {
	var existingPayload map[string]interface{}
	if err := json.Unmarshal(existingContent, &existingPayload); err != nil {
		return nil, fmt.Errorf("parse existing request payload: %w", err)
	}

	var newPayload map[string]interface{}
	if err := json.Unmarshal(newContent, &newPayload); err != nil {
		return nil, fmt.Errorf("parse new request payload: %w", err)
	}

	if !isGCPStorageBucketRequestPayload(newPayload) || !isGCPStorageBucketRequestPayload(existingPayload) {
		return newContent, nil
	}

	mergedPayload := cloneJSONMap(existingPayload)
	for key, value := range newPayload {
		if key == "config" {
			continue
		}
		mergedPayload[key] = value
	}

	existingConfig := extractRequestConfigMap(existingPayload)
	newConfig := extractRequestConfigMap(newPayload)
	mergedConfig := cloneJSONMap(existingConfig)

	buckets, err := mergeStorageBucketEntries(mergedConfig, newConfig)
	if err != nil {
		return nil, err
	}

	for key, value := range newConfig {
		if key == "buckets" || isStorageBucketConfigField(key) {
			continue
		}
		mergedConfig[key] = value
	}

	if len(buckets) > 0 {
		mergedConfig["buckets"] = buckets
		mergedConfig["bucket_count"] = len(buckets)
		applyPrimaryStorageBucketFields(mergedConfig, buckets[len(buckets)-1])
	}

	mergedPayload["config"] = mergedConfig
	return json.MarshalIndent(mergedPayload, "", "  ")
}

func isGCPStorageBucketRequestPayload(payload map[string]interface{}) bool {
	if payload == nil {
		return false
	}
	cloud := strings.ToLower(strings.TrimSpace(stringValue(payload["cloud"])))
	service := normalizeStorageBucketServiceKey(stringValue(payload["service"]))
	if cloud != "gcp" || service != "cloud-storage" {
		return false
	}

	config := extractRequestConfigMap(payload)
	if _, ok := storageBucketEntryFromConfig(config); ok {
		return true
	}
	if raw, ok := config["buckets"]; ok && raw != nil {
		return true
	}
	return false
}

func normalizeStorageBucketServiceKey(service string) string {
	switch strings.TrimSpace(strings.ToLower(service)) {
	case "storage", "cloud-storage", "cloud_storage", "cloud storage":
		return "cloud-storage"
	default:
		return strings.TrimSpace(strings.ToLower(service))
	}
}

func extractRequestConfigMap(payload map[string]interface{}) map[string]interface{} {
	if payload == nil {
		return map[string]interface{}{}
	}
	if rawConfig, ok := payload["config"].(map[string]interface{}); ok && rawConfig != nil {
		return rawConfig
	}
	return map[string]interface{}{}
}

func mergeStorageBucketEntries(existingConfig, newConfig map[string]interface{}) ([]map[string]interface{}, error) {
	existingEntries, err := collectStorageBucketEntries(existingConfig)
	if err != nil {
		return nil, err
	}

	newEntry, ok := storageBucketEntryFromConfig(newConfig)
	if !ok {
		return existingEntries, nil
	}
	return upsertStorageBucketEntry(existingEntries, newEntry), nil
}

func collectStorageBucketEntries(config map[string]interface{}) ([]map[string]interface{}, error) {
	entries := make([]map[string]interface{}, 0)
	if config == nil {
		return entries, nil
	}

	if rawBuckets, ok := config["buckets"]; ok && rawBuckets != nil {
		normalized, err := normalizeStorageBucketEntries(rawBuckets)
		if err != nil {
			return nil, err
		}
		for _, entry := range normalized {
			entries = upsertStorageBucketEntry(entries, entry)
		}
	}

	if singleEntry, ok := storageBucketEntryFromConfig(config); ok {
		entries = upsertStorageBucketEntry(entries, singleEntry)
	}

	return entries, nil
}

func normalizeStorageBucketEntries(raw any) ([]map[string]interface{}, error) {
	switch value := raw.(type) {
	case []map[string]interface{}:
		out := make([]map[string]interface{}, 0, len(value))
		for _, item := range value {
			entry, ok := storageBucketEntryFromConfig(item)
			if !ok {
				continue
			}
			out = append(out, entry)
		}
		return out, nil
	case []interface{}:
		out := make([]map[string]interface{}, 0, len(value))
		for index, item := range value {
			itemMap, err := coerceJSONMap(item)
			if err != nil {
				return nil, fmt.Errorf("invalid storage bucket item %d", index+1)
			}
			entry, ok := storageBucketEntryFromConfig(itemMap)
			if !ok {
				continue
			}
			out = append(out, entry)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("storage bucket list must be an array")
	}
}

func coerceJSONMap(raw any) (map[string]interface{}, error) {
	if rawMap, ok := raw.(map[string]interface{}); ok && rawMap != nil {
		return rawMap, nil
	}

	bytes, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(bytes, &decoded); err != nil {
		return nil, err
	}
	return decoded, nil
}

func storageBucketEntryFromConfig(config map[string]interface{}) (map[string]interface{}, bool) {
	if config == nil {
		return nil, false
	}

	bucketName := strings.TrimSpace(stringValue(config["bucket_name"]))
	if bucketName == "" {
		return nil, false
	}

	entry := map[string]interface{}{
		"bucket_name": bucketName,
	}
	for _, field := range storageBucketConfigFields {
		if field == "bucket_name" {
			continue
		}
		if value, ok := config[field]; ok && value != nil {
			entry[field] = value
		}
	}
	return entry, true
}

func upsertStorageBucketEntry(entries []map[string]interface{}, entry map[string]interface{}) []map[string]interface{} {
	if entry == nil {
		return entries
	}

	targetName := strings.ToLower(strings.TrimSpace(stringValue(entry["bucket_name"])))
	if targetName == "" {
		return entries
	}

	clonedEntry := cloneJSONMap(entry)
	for index, existing := range entries {
		if strings.ToLower(strings.TrimSpace(stringValue(existing["bucket_name"]))) == targetName {
			entries[index] = clonedEntry
			return entries
		}
	}
	return append(entries, clonedEntry)
}

func applyPrimaryStorageBucketFields(config map[string]interface{}, entry map[string]interface{}) {
	if config == nil {
		return
	}

	for _, field := range storageBucketConfigFields {
		if value, ok := entry[field]; ok {
			config[field] = value
		} else {
			delete(config, field)
		}
	}
}

func isStorageBucketConfigField(field string) bool {
	for _, name := range storageBucketConfigFields {
		if name == field {
			return true
		}
	}
	return false
}

func cloneJSONMap(source map[string]interface{}) map[string]interface{} {
	if source == nil {
		return map[string]interface{}{}
	}
	cloned := make(map[string]interface{}, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func CreateGitHubPRWithFiles(branchName string, files map[string][]byte, title, body string) (string, error) {
	return createGitHubPRWithFilesOn(defaultGitHubRepoIdentity(), branchName, files, title, body)
}

func createGitHubPRWithFilesOn(identity gitHubRepoIdentity, branchName string, files map[string][]byte, title, body string) (string, error) {
	ctx := context.Background()
	owner, repo, base := writeCoords(identity)

	if GitHubToken == "" {
		return "", fmt.Errorf("GITHUB_TOKEN environment variable is required")
	}
	if len(files) == 0 {
		return "", fmt.Errorf("at least one file is required")
	}

	ts := oauth2.StaticTokenSource(
		&oauth2.Token{AccessToken: GitHubToken},
	)
	tc := gitHubHTTPClient(ctx, ts)
	client := github.NewClient(tc)

	baseRef, _, err := client.Git.GetRef(
		ctx, owner, repo, "refs/heads/"+base,
	)
	if err != nil {
		return "", fmt.Errorf("failed to get base branch: %w", err)
	}

	branchRef := "refs/heads/" + branchName
	_, _, branchErr := client.Git.GetRef(ctx, owner, repo, branchRef)
	if branchErr == nil {
		log.Printf("Branch %s already exists, updating it", branchName)
		AppendGitHubLog("branch_exists", fmt.Sprintf("Branch %s already exists, updating it", branchName), branchName)
	} else {
		newRef := &github.Reference{
			Ref: github.String(branchRef),
			Object: &github.GitObject{
				SHA: baseRef.Object.SHA,
			},
		}
		_, _, err = client.Git.CreateRef(ctx, owner, repo, newRef)
		if err != nil {
			return "", fmt.Errorf("failed to create branch: %w", err)
		}
		log.Printf("Created new branch: %s", branchName)
		AppendGitHubLog("branch_created", fmt.Sprintf("Created new branch: %s", branchName), branchName)
	}

	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	for _, filePath := range paths {
		content := files[filePath]
		fileContent, _, _, err := client.Repositories.GetContents(
			ctx, owner, repo, filePath, &github.RepositoryContentGetOptions{
				Ref: branchName,
			},
		)

		var sha *string
		if err == nil && fileContent != nil {
			sha = fileContent.SHA
			log.Printf("File %s exists, will update it", filePath)
			AppendGitHubLog("file_update", fmt.Sprintf("File %s exists, updating it", filePath), filePath)
		} else {
			log.Printf("File %s does not exist, will create it", filePath)
			AppendGitHubLog("file_create", fmt.Sprintf("File %s does not exist, creating it", filePath), filePath)
		}

		mergedContent := content
		if sha != nil {
			mergedContent, err = maybeMergeGitHubRequestContent(filePath, fileContent, content)
			if err != nil {
				return "", fmt.Errorf("failed to prepare request content for %s: %w", filePath, err)
			}
		}

		opts := &github.RepositoryContentFileOptions{
			Message: github.String(fmt.Sprintf("Add/Update infra config: %s", filePath)),
			Content: mergedContent,
			Branch:  github.String(branchName),
		}
		if sha != nil {
			opts.SHA = sha
		}

		if _, _, err := client.Repositories.CreateFile(
			ctx, owner, repo, filePath, opts,
		); err != nil {
			return "", fmt.Errorf("failed to create/update file %s: %w", filePath, err)
		}
	}

	prs, _, err := client.PullRequests.List(ctx, owner, repo, &github.PullRequestListOptions{
		State: "open",
		Head:  fmt.Sprintf("%s:%s", owner, branchName),
		Base:  base,
	})
	if err != nil {
		return "", fmt.Errorf("failed to check existing PRs: %w", err)
	}
	if len(prs) > 0 {
		log.Printf("PR already exists for branch %s, returning existing PR", branchName)
		AppendGitHubLog("pr_exists", fmt.Sprintf("PR already exists for branch %s", branchName), prs[0].GetHTMLURL())
		return prs[0].GetHTMLURL(), nil
	}

	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("Infrastructure: %s", branchName)
	}
	if strings.TrimSpace(body) == "" {
		body = fmt.Sprintf("Auto-generated infrastructure request\n\n**Branch:** %s", branchName)
	}

	pr := &github.NewPullRequest{
		Title: github.String(title),
		Head:  github.String(branchName),
		Base:  github.String(base),
		Body:  github.String(body),
	}

	createdPR, _, err := client.PullRequests.Create(
		ctx, owner, repo, pr,
	)
	if err != nil {
		return "", fmt.Errorf("failed to create PR: %w", err)
	}

	log.Printf("Created PR #%d: %s", createdPR.GetNumber(), createdPR.GetHTMLURL())
	AppendGitHubLog("pr_created", fmt.Sprintf("Created PR #%d: %s", createdPR.GetNumber(), createdPR.GetHTMLURL()), createdPR.GetHTMLURL())
	return createdPR.GetHTMLURL(), nil
}

// Helper functions to extract team and env from branch name
func writeCoords(identity gitHubRepoIdentity) (owner, repo, base string) {
	owner = strings.TrimSpace(identity.Owner)
	repo = strings.TrimSpace(identity.Name)
	base = strings.TrimSpace(identity.BaseBranch)
	if owner == "" {
		owner = GitHubOwner
	}
	if repo == "" {
		repo = GitHubRepo
	}
	if base == "" {
		base = BaseBranch
	}
	return owner, repo, base
}

func extractTeamFromBranch(branchName string) string {
	parts := strings.Split(branchName, "/")
	if len(parts) >= 6 && strings.EqualFold(parts[0], "project") {
		return parts[2]
	}
	if len(parts) > 0 {
		return parts[0]
	}
	return branchName
}

func extractCloudFromBranch(branchName string) string {
	parts := strings.Split(branchName, "/")
	// project/{project}/{team}/{cloud}/{env}/{service}/{request}
	if len(parts) >= 7 && strings.EqualFold(parts[0], "project") {
		return parts[3]
	}
	return ""
}

func extractEnvFromBranch(branchName string) string {
	parts := strings.Split(branchName, "/")
	if len(parts) >= 7 && strings.EqualFold(parts[0], "project") {
		return parts[4]
	}
	if len(parts) >= 6 && strings.EqualFold(parts[0], "project") {
		return parts[4]
	}
	if len(parts) > 1 {
		return parts[1]
	}
	return ""
}

func extractServiceFromBranch(branchName string) string {
	parts := strings.Split(branchName, "/")
	if len(parts) >= 7 && strings.EqualFold(parts[0], "project") {
		return parts[5]
	}
	return ""
}

// openPullRequestOnBranch gives the open pull request of a branch, or "" when there is none.
func openPullRequestOnBranch(identity gitHubRepoIdentity, branchName string) (string, error) {
	if GitHubToken == "" {
		return "", fmt.Errorf("GITHUB_TOKEN environment variable is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	owner, repo, base := writeCoords(identity)
	client := github.NewClient(oauth2.NewClient(ctx, oauth2.StaticTokenSource(&oauth2.Token{AccessToken: GitHubToken})))
	prs, _, err := client.PullRequests.List(ctx, owner, repo, &github.PullRequestListOptions{
		State: "open", Head: owner + ":" + branchName, Base: base,
	})
	if err != nil {
		return "", fmt.Errorf("failed to check existing PRs: %w", err)
	}
	if len(prs) == 0 {
		return "", nil
	}
	return prs[0].GetHTMLURL(), nil
}
