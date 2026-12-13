// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/go-github/github"
	"golang.org/x/mod/modfile"
	"golang.org/x/oauth2"

	"github.com/esacteksab/httpcache"
	"github.com/esacteksab/httpcache/diskcache"
)

// newRepoDays is how young a repository has to be to get a "new" warning.
const newRepoDays = 30

const separator = "B===================================================D"

// diag prints diagnostics (token, cache, rate limit) to stderr so stdout
// only carries results, which keeps --json output clean.
var diag = log.New(os.Stderr, "", 0)

type Module struct {
	Module string
	Name   string
	Host   string
	Owner  string
	Repo   string
}

// Report is what Clyde found for one module.
type Report struct {
	Module   string    `json:"module"`
	Checked  bool      `json:"checked"`
	Skipped  string    `json:"skipped,omitempty"`
	Error    string    `json:"error,omitempty"`
	Facts    *Facts    `json:"facts,omitempty"`
	Warnings []Warning `json:"warnings"`
}

// Facts are taken as-is from the GitHub API.
type Facts struct {
	Repo      string     `json:"repo"`
	URL       string     `json:"url"`
	CreatedAt time.Time  `json:"created_at"`
	AgeDays   int        `json:"age_days"`
	PushedAt  *time.Time `json:"pushed_at,omitempty"`
	Stars     int        `json:"stars"`
	Archived  bool       `json:"archived"`
	Fork      bool       `json:"fork"`
	Parent    string     `json:"parent,omitempty"`
	Source    string     `json:"source,omitempty"`
}

// Warning is one thing about a repository worth a second look.
type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type CachingTransport struct {
	Transport http.RoundTripper
}

func (t *CachingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.Transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}

	// Check if response came from cache
	if resp.Header.Get(httpcache.XFromCache) == "1" {
		diag.Println("RESPONSE SERVED FROM CACHE")
	} else {
		diag.Println("RESPONSE NOT FROM CACHE")
	}

	// Check for auth header (don't print the actual token)
	if req.Header.Get("Authorization") != "" {
		diag.Println("Request contains Authorization header")
	} else {
		diag.Println("No Authorization header found!")
	}

	return resp, nil
}

func usage() {
	fmt.Fprintf(os.Stderr, `Usage: clyde [--json] [owner/repo ...]

Checks each GitHub repo given. With no repos, checks every module in ./go.mod.
Repos can be owner/repo, github.com/owner/repo or https://github.com/owner/repo.

  --json   print results as JSON
`)
}

func main() {
	jsonOut := false
	var args []string

	// Parsed by hand so --json works before or after the repos.
	for _, a := range os.Args[1:] {
		switch a {
		case "--json", "-json":
			jsonOut = true
		case "-h", "-help", "--help":
			usage()
			return
		default:
			args = append(args, a)
		}
	}

	client := newClient()
	ctx := context.Background()
	reports := []Report{}

	if len(args) > 0 {
		for _, arg := range args {
			m, err := parseArg(arg)
			if err != nil {
				reports = append(
					reports,
					Report{Module: arg, Error: err.Error(), Warnings: []Warning{}},
				)
				continue
			}
			reports = append(reports, check(ctx, client, m))
		}
	} else {
		fileBytes, err := os.ReadFile("go.mod")
		if err != nil {
			log.Fatal(err)
		}

		mod, err := modfile.Parse("go.mod", fileBytes, nil)
		if err != nil {
			log.Fatal(err)
		}

		diag.Printf("Checking %d modules from go.mod\n", len(mod.Require))
		for _, req := range mod.Require {
			reports = append(reports, check(ctx, client, parseModule(req.Mod.Path)))
		}
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(reports); err != nil {
			log.Fatal(err)
		}
		return
	}

	for _, r := range reports {
		printReport(r)
	}
}

// parseArg accepts owner/repo, github.com/owner/repo or https://github.com/owner/repo.
func parseArg(arg string) (Module, error) {
	a := strings.TrimPrefix(arg, "https://")
	a = strings.TrimPrefix(a, "http://")
	a = strings.TrimSuffix(a, "/")
	a = strings.TrimSuffix(a, ".git")

	if strings.Count(a, "/") == 1 {
		a = "github.com/" + a
	}

	m := parseModule(a)
	if m.Owner == "" || m.Repo == "" {
		return m, fmt.Errorf("%q isn't owner/repo or github.com/owner/repo", arg)
	}
	return m, nil
}

func parseModule(module string) (m Module) {
	m.Name = module
	s := strings.Split(module, "/")
	if len(s) > 2 { //nolint:mnd
		m.Host = s[0]
		m.Owner = s[1]
		m.Repo = s[2]
	}
	return m
}

// newClient builds one GitHub client, with a disk cache, for the whole run.
func newClient() *github.Client {
	projectCacheDir, err := os.UserCacheDir()
	if err != nil {
		log.Fatalf("Cache Directory: %s not found", projectCacheDir)
	}

	clydeDir := filepath.Join(projectCacheDir, "clyde")
	if err := os.MkdirAll(clydeDir, 0o750); err != nil { //nolint:mnd
		log.Fatalf("Could not create clyde directory: %v", err)
	}

	cacheTransport := httpcache.NewTransport(diskcache.New(clydeDir))
	// The debug transport sits between auth and cache, so it sees the
	// Authorization header and whether the response came from the cache.
	debugTransport := &CachingTransport{Transport: cacheTransport}

	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		diag.Println(
			"No GITHUB_TOKEN found in environment. Using unauthenticated client with lower rate limits.",
		)
		return github.NewClient(&http.Client{Transport: debugTransport})
	}

	diag.Println("🔑 Found GITHUB_TOKEN in environment.")
	authTransport := &oauth2.Transport{
		Base:   debugTransport,
		Source: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token}),
	}
	return github.NewClient(&http.Client{Transport: authTransport})
}

// check looks a module up on GitHub and records the facts and warnings.
func check(ctx context.Context, client *github.Client, m Module) Report {
	r := Report{Module: m.Name, Warnings: []Warning{}}

	if m.Host != "github.com" {
		r.Skipped = "not hosted on GitHub"
		return r
	}

	repo, resp, err := client.Repositories.Get(ctx, m.Owner, m.Repo)
	if resp != nil {
		logRate(resp.Rate)
	}

	if err != nil {
		return failedReport(r, m, resp, err)
	}

	r.Checked = true
	r.Facts = factsFor(repo)
	r.Warnings = warningsFor(m, r.Facts)
	return r
}

// failedReport records why a lookup failed. A 404 still counts as checked,
// with a not_found warning, since a missing repo is itself worth flagging.
func failedReport(r Report, m Module, resp *github.Response, err error) Report {
	var rateErr *github.RateLimitError
	var abuseErr *github.AbuseRateLimitError

	switch {
	case errors.As(err, &rateErr):
		r.Error = "hit GitHub rate limit, resets at " +
			rateErr.Rate.Reset.Time.Local().Format("2006-01-02 15:04:05")
	case errors.As(err, &abuseErr):
		r.Error = "hit GitHub secondary rate limit"
	case resp != nil && resp.StatusCode == http.StatusNotFound:
		r.Checked = true
		r.Warnings = append(r.Warnings, Warning{
			Code: "not_found",
			Message: fmt.Sprintf(
				"%s/%s not found on GitHub (deleted, private, or the path is wrong)",
				m.Owner,
				m.Repo,
			),
		})
	default:
		r.Error = err.Error()
	}
	return r
}

// factsFor copies the facts Clyde reports from the GitHub API response.
func factsFor(repo *github.Repository) *Facts {
	f := &Facts{
		Repo:     repo.GetFullName(),
		URL:      repo.GetHTMLURL(),
		Stars:    repo.GetStargazersCount(),
		Archived: repo.GetArchived(),
		Fork:     repo.GetFork(),
	}

	if created := repo.GetCreatedAt().Time; !created.IsZero() {
		f.CreatedAt = created
		f.AgeDays = int(time.Since(created).Hours() / 24) //nolint:mnd
	}

	if pushed := repo.GetPushedAt().Time; !pushed.IsZero() {
		f.PushedAt = &pushed
	}

	if f.Fork {
		f.Parent = repo.GetParent().GetFullName()
		if source := repo.GetSource().GetFullName(); source != f.Parent {
			f.Source = source
		}
	}
	return f
}

// warningsFor flags the facts worth a second look.
func warningsFor(m Module, f *Facts) []Warning {
	warnings := []Warning{}

	requested := m.Owner + "/" + m.Repo
	if f.Repo != "" && !strings.EqualFold(f.Repo, requested) {
		warnings = append(warnings, Warning{
			Code: "moved",
			Message: fmt.Sprintf(
				"module path points to %s, but GitHub redirects to %s",
				requested,
				f.Repo,
			),
		})
	}

	if f.Fork {
		msg := "repository is a fork"
		if f.Parent != "" {
			msg = "fork of " + f.Parent
		}
		warnings = append(warnings, Warning{Code: "fork", Message: msg})
	}

	if !f.CreatedAt.IsZero() && f.AgeDays < newRepoDays {
		warnings = append(warnings, Warning{
			Code:    "new",
			Message: fmt.Sprintf("created %d days ago", f.AgeDays),
		})
	}

	if f.Archived {
		warnings = append(warnings, Warning{Code: "archived", Message: "repository is archived"})
	}

	return warnings
}

func logRate(rate github.Rate) {
	diag.Printf("Rate limit: %d/%d, resets at %v\n",
		rate.Remaining,
		rate.Limit,
		rate.Reset.Time.Local().Format("2006-01-02-15:04:05"))

	// Check if rate limit is for authenticated or unauthenticated requests
	if rate.Limit >= 5000 { //nolint:mnd
		diag.Println("Using authenticated rate limits (5000+/hour)")
	} else if rate.Limit <= 60 { //nolint:mnd
		diag.Println("Using unauthenticated rate limits (60/hour)")
	}
}

func printReport(r Report) {
	fmt.Println()
	fmt.Println(r.Module)

	switch {
	case r.Skipped != "":
		fmt.Printf("   Skipped: %s\n", r.Skipped)
	case r.Error != "":
		fmt.Printf("   Couldn't check: %s\n", r.Error)
	}

	if f := r.Facts; f != nil {
		fmt.Println()
		fmt.Printf("  Repo:       %s\n", f.Repo)
		if !f.CreatedAt.IsZero() {
			fmt.Printf(
				"  Created:    %s (%d days ago)\n",
				f.CreatedAt.Format("2006-01-02"),
				f.AgeDays,
			)
		}
		if f.PushedAt != nil {
			fmt.Printf("  Last push:  %s\n", f.PushedAt.Format("2006-01-02"))
		} else {
			fmt.Println("  Last push:  never")
		}
		fmt.Printf("  Stars:      %d\n", f.Stars)
		fmt.Printf("  Archived:   %s\n", yesNo(f.Archived))

		fork := yesNo(f.Fork)
		if f.Parent != "" {
			fork += ", of " + f.Parent
		}
		if f.Source != "" {
			fork += " (originally " + f.Source + ")"
		}
		fmt.Printf("  Fork:       %s\n", fork)
	}

	fmt.Println()
	fmt.Println(separator)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
