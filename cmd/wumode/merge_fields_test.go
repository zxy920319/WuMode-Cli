package main

import (
	"errors"
	"strings"
	"testing"
)

func TestMergedPRMetadata(t *testing.T) {
	v := ticketView{}
	v.Requirements.Repository.CanonicalURL = "https://github.com/sample/repo.git"
	v.Requirements.Repository.Branch = "main"
	v.Requirements.Inherited = "release"
	ticket := &v.Requirements.Ticket
	ticket.Type, ticket.Gate, ticket.WorkBranch = "code", "merged", "fix"
	pr := pullInfo{Number: 9, Merged: true, Result: strings.Repeat("a", 40)}
	pr.Head.Ref, pr.Base.Ref = "fix", "release"
	pr.Head.SHA = strings.Repeat("b", 40)
	pr.Head.Repo.ID, pr.Head.Repo.Name = 1, "sample/repo"
	pr.Base.Repo = pr.Head.Repo
	lookup := func(repo string, n int64) (pullInfo, error) {
		if repo != "sample/repo" || n != 9 {
			t.Fatal(repo, n)
		}
		return pr, nil
	}
	flags := lifecycleFlags{PR: 9}
	if err := mergeFields(v, &flags, lookup); err != nil || flags.Head != pr.Head.SHA || flags.Result != pr.Result || flags.Evidence != nil {
		t.Fatal(flags, err)
	}
	for _, change := range []func(*pullInfo){
		func(p *pullInfo) { p.Merged = false },
		func(p *pullInfo) { p.Head.Repo.ID = 2 },
		func(p *pullInfo) { p.Head.Ref = "other" },
		func(p *pullInfo) { p.Base.Ref = "main" },
		func(p *pullInfo) { p.Base.Repo.Name = "other/repo" },
		func(p *pullInfo) { p.Result = "invalid" },
		func(p *pullInfo) { p.Number++ },
	} {
		bad := pr
		change(&bad)
		f := lifecycleFlags{PR: 9}
		if err := mergeFields(v, &f, func(string, int64) (pullInfo, error) { return bad, nil }); err == nil || f.Head != "" || f.Result != "" {
			t.Fatal(bad)
		}
	}
	f := lifecycleFlags{PR: 9, Head: strings.Repeat("c", 40)}
	if mergeFields(v, &f, lookup) == nil {
		t.Fatal("overrode explicit hash")
	}
	f = lifecycleFlags{PR: 9, PullURL: "https://github.com/other/repo/pull/9"}
	if mergeFields(v, &f, nil) == nil {
		t.Fatal("used foreign URL")
	}
	f = lifecycleFlags{PR: 9}
	if mergeFields(v, &f, func(string, int64) (pullInfo, error) { return pullInfo{}, errors.New("denied") }) == nil {
		t.Fatal("ignored denial")
	}
}
