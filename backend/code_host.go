package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/go-github/v61/github"
)

// codeFile is one file of a repository at one commit.
type codeFile struct {
	Path string
	Mode string
	SHA  string
}

// codeHost is all that a code change may do in a repository. It can't merge, and it can't write to a branch that
// already exists.
type codeHost interface {
	Head(ctx context.Context, branch string) (commit string, err error)
	Files(ctx context.Context, commit string) ([]codeFile, error)
	Read(ctx context.Context, sha string) (string, error)
	Public(ctx context.Context) bool
	Propose(ctx context.Context, p codeProposal) (number int, address string, err error)
	State(ctx context.Context, number int) (state string, merged *time.Time, err error)
}

type codeProposal struct {
	Base, Commit, Branch, Title, Body string
	Files                             []codeFile // the SHA is not used
	Texts                             []string
}

// openCodeHost is replaceable in tests.
var openCodeHost = func(owner, name string, write bool) (codeHost, error) {
	use := gitHubReadCode
	if write {
		use = gitHubWriteCode
	}
	client, err := gitHubClientWith(owner, name, use)
	if err != nil {
		return nil, err
	}
	return gitHubCode{client, owner, name}, nil
}

type gitHubCode struct {
	client      *github.Client
	owner, name string
}

// gitHubWords turns an answer of GitHub into words that say what to do.
func gitHubWords(err error, doing string) error {
	var answer *github.ErrorResponse
	if errors.As(err, &answer) && answer.Response != nil {
		switch answer.Response.StatusCode {
		case http.StatusUnauthorized:
			return errors.New("GitHub refused the key of this server. A manager must set a new one.")
		case http.StatusForbidden, http.StatusNotFound:
			return errors.New("GitHub did not allow us to " + doing + ". Allow writing of Contents and Pull requests for this repository.")
		}
	}
	return errors.New("GitHub could not " + doing + ". Try again.")
}

func (g gitHubCode) Head(ctx context.Context, branch string) (string, error) {
	ref, _, err := g.client.Git.GetRef(ctx, g.owner, g.name, "refs/heads/"+branch)
	if err != nil {
		return "", gitHubWords(err, "read the main branch")
	}
	return ref.GetObject().GetSHA(), nil
}

func (g gitHubCode) Files(ctx context.Context, commit string) ([]codeFile, error) {
	tree, _, err := g.client.Git.GetTree(ctx, g.owner, g.name, commit, true)
	if err != nil {
		return nil, gitHubWords(err, "list the files")
	}
	if tree.GetTruncated() {
		return nil, errors.New("This repository has too many files to search.")
	}
	out := []codeFile{}
	for _, e := range tree.Entries {
		// Links and submodules are no plain files.
		if e.GetType() == "blob" && (e.GetMode() == "100644" || e.GetMode() == "100755") && e.GetSize() < 1<<20 {
			out = append(out, codeFile{e.GetPath(), e.GetMode(), e.GetSHA()})
		}
	}
	return out, nil
}

func (g gitHubCode) Read(ctx context.Context, sha string) (string, error) {
	raw, _, err := g.client.Git.GetBlobRaw(ctx, g.owner, g.name, sha)
	if err != nil {
		return "", gitHubWords(err, "read a file")
	}
	return string(raw), nil
}

func (g gitHubCode) Public(ctx context.Context) bool {
	repo, _, err := g.client.Repositories.Get(ctx, g.owner, g.name)
	return err != nil || !repo.GetPrivate() // When GitHub does not say, we stay careful.
}

// Propose makes one commit on a new branch and opens a draft pull request. After a failure it removes its own branch.
func (g gitHubCode) Propose(ctx context.Context, p codeProposal) (int, string, error) {
	const doing = "open the pull request"
	base, _, err := g.client.Git.GetCommit(ctx, g.owner, g.name, p.Commit)
	if err != nil {
		return 0, "", gitHubWords(err, doing)
	}
	entries := []*github.TreeEntry{}
	for i, f := range p.Files {
		entries = append(entries, &github.TreeEntry{Path: github.String(f.Path), Mode: github.String(f.Mode), Type: github.String("blob"), Content: github.String(p.Texts[i])})
	}
	tree, _, err := g.client.Git.CreateTree(ctx, g.owner, g.name, base.GetTree().GetSHA(), entries)
	if err != nil {
		return 0, "", gitHubWords(err, doing)
	}
	commit, _, err := g.client.Git.CreateCommit(ctx, g.owner, g.name, &github.Commit{Message: github.String(p.Title), Tree: tree, Parents: []*github.Commit{{SHA: github.String(p.Commit)}}}, nil)
	if err != nil {
		return 0, "", gitHubWords(err, doing)
	}
	ref := "refs/heads/" + p.Branch
	if _, _, err := g.client.Git.CreateRef(ctx, g.owner, g.name, &github.Reference{Ref: github.String(ref), Object: &github.GitObject{SHA: commit.SHA}}); err != nil {
		return 0, "", gitHubWords(err, doing)
	}
	ask := &github.NewPullRequest{Title: github.String(p.Title), Head: github.String(p.Branch), Base: github.String(p.Base), Body: github.String(p.Body), Draft: github.Bool(true)}
	made, _, err := g.client.PullRequests.Create(ctx, g.owner, g.name, ask)
	var answer *github.ErrorResponse
	if errors.As(err, &answer) && answer.Response != nil && answer.Response.StatusCode == http.StatusUnprocessableEntity {
		// Some repositories have no drafts. A normal pull request is not merged by itself either.
		ask.Draft, ask.Title = github.Bool(false), github.String("Draft: "+p.Title)
		made, _, err = g.client.PullRequests.Create(ctx, g.owner, g.name, ask)
	}
	if err != nil {
		if _, gone := g.client.Git.DeleteRef(ctx, g.owner, g.name, ref); gone != nil {
			return 0, "", errors.New(gitHubWords(err, doing).Error() + " The new branch " + p.Branch + " is still there.")
		}
		return 0, "", gitHubWords(err, doing)
	}
	return made.GetNumber(), made.GetHTMLURL(), nil
}

func (g gitHubCode) State(ctx context.Context, number int) (string, *time.Time, error) {
	pr, _, err := g.client.PullRequests.Get(ctx, g.owner, g.name, number)
	if err != nil {
		return "", nil, gitHubWords(err, "read the pull request")
	}
	if pr.MergedAt != nil {
		return "merged", &pr.MergedAt.Time, nil
	}
	return pr.GetState(), nil, nil // open or closed
}
