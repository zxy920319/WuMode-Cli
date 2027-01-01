package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/zxy920319/WuMode-Cli/internal/core/repository"
)

var mergeSHA = regexp.MustCompile("^[0-9a-f]{40}$")

type pullSide struct {
	Ref, SHA string
	Repo     struct {
		ID   int64
		Name string `json:"full_name"`
	}
}

type pullInfo struct {
	Number     int64
	Merged     bool
	Result     string `json:"merge_commit_sha"`
	Base, Head pullSide
}

// Read only from the repository pinned in the Hub ticket. gh handles its
// own credentials. Never forward provider output or auth diagnostics to a model.
func githubPull(repo string, number int64) (pullInfo, error) {
	var pr pullInfo
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gh", "api", "--hostname", "github.com", "repos/"+repo+"/pulls/"+strconv.FormatInt(number, 10), "--jq",
		`{number,merged,merge_commit_sha,head:(.head|{ref,sha,repo:(.repo|{id,full_name})}),base:(.base|{ref,repo:(.repo|{id,full_name})})}`)
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	data, err := cmd.Output()
	if err != nil || json.Unmarshal(data, &pr) != nil {
		return pullInfo{}, fmt.Errorf("cannot read the linked GitHub PR with gh; verify access or provide verified --head and --result")
	}
	return pr, nil
}

// Populate only machine-verifiable fields. The Hub remains responsible
// for delivery gates, including ancestry and the current binding.
func mergeFields(v ticketView, f *lifecycleFlags, lookup func(string, int64) (pullInfo, error)) error {
	if f.PR == 0 {
		return nil
	}
	t := v.Requirements.Ticket
	if t.Type != "code" || t.Gate != "merged" {
		return fmt.Errorf("--pr is for code tickets with a merge gate")
	}
	repo := githubFullName(v.Requirements.Repository.CanonicalURL)
	if !repository.ValidFullName(repo) || f.PullURL != "" && !strings.EqualFold(f.PullURL, fmt.Sprintf("https://github.com/%s/pull/%d", repo, f.PR)) {
		return fmt.Errorf("PR must belong to the bound GitHub repository")
	}
	if f.Head != "" && f.Result != "" {
		return nil
	}
	target := t.Target
	if target == "" {
		target = v.Requirements.Inherited
	}
	if target == "" {
		target = v.Requirements.Repository.Branch
	}
	if !repository.ValidBranch(t.WorkBranch) || !repository.ValidBranch(target) || t.WorkBranch == target {
		return fmt.Errorf("missing or ambiguous work and target branches")
	}
	pr, err := lookup(repo, f.PR)
	if err != nil {
		return err
	}
	if pr.Number != f.PR || !pr.Merged || pr.Base.Ref != target || pr.Head.Ref != t.WorkBranch ||
		pr.Base.Repo.ID <= 0 || pr.Base.Repo.ID != pr.Head.Repo.ID || !strings.EqualFold(pr.Base.Repo.Name, repo) || !strings.EqualFold(pr.Head.Repo.Name, repo) ||
		!mergeSHA.MatchString(pr.Head.SHA) || !mergeSHA.MatchString(pr.Result) ||
		f.Head != "" && f.Head != pr.Head.SHA || f.Result != "" && f.Result != pr.Result {
		return fmt.Errorf("PR is unmerged or its repository, branches or commits disagree with the ticket")
	}
	f.Head, f.Result = pr.Head.SHA, pr.Result
	return nil
}
