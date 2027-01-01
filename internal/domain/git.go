package domain

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode"
)

// Bounds for forge-agnostic Git metadata stored on a card.
const (
	MaxGitFiles       = 30
	MaxGitFileLen     = 300
	MaxExternalLinks  = 10
	MaxExternalURLLen = 1000
	MaxLinkLabelLen   = 80
)

var allowedLinkKinds = []string{"review", "commit", "ci", "preview", "other"}

// ExternalLink is a forge-agnostic URL attached to a card's Git metadata
// (for example a pull/merge request, commit view, CI run, or preview app).
type ExternalLink struct {
	Kind  string
	URL   string
	Label string
}

// GitInfo holds a forge-agnostic snapshot of local Git work posted by the CLI
// or an agent.
type GitInfo struct {
	BaseCommit   string
	HeadCommit   string
	CommitCount  int
	Additions    int
	Deletions    int
	FilesTouched []string
	Links        []ExternalLink
}

// Empty reports whether g carries no Git metadata at all.
func (g GitInfo) Empty() bool {
	return g.BaseCommit == "" && g.HeadCommit == "" && g.CommitCount == 0 &&
		g.Additions == 0 && g.Deletions == 0 && len(g.FilesTouched) == 0 && len(g.Links) == 0
}

// Validate checks every field of g.
func (g GitInfo) Validate() error {
	var errs []error
	if g.BaseCommit != "" && !validCommitSHA(g.BaseCommit) {
		errs = append(errs, invalid("git.base_commit", "must be 7 to 64 hex characters"))
	}
	if g.HeadCommit != "" && !validCommitSHA(g.HeadCommit) {
		errs = append(errs, invalid("git.head_commit", "must be 7 to 64 hex characters"))
	}
	if g.CommitCount < 0 {
		errs = append(errs, invalid("git.commit_count", "must not be negative"))
	}
	if g.Additions < 0 {
		errs = append(errs, invalid("git.additions", "must not be negative"))
	}
	if g.Deletions < 0 {
		errs = append(errs, invalid("git.deletions", "must not be negative"))
	}
	if len(g.FilesTouched) > MaxGitFiles {
		errs = append(errs, invalid("git.files_touched", "at most 30 paths"))
	}
	for _, f := range g.FilesTouched {
		f = strings.TrimSpace(f)
		if f == "" || len(f) > MaxGitFileLen || strings.ContainsFunc(f, unicode.IsControl) {
			errs = append(errs, invalid("git.files_touched", "each path must be 1 to 300 printable characters"))
			break
		}
	}
	if len(g.Links) > MaxExternalLinks {
		errs = append(errs, invalid("git.links", "at most 10 links"))
	}
	for _, l := range g.Links {
		if !slices.Contains(allowedLinkKinds, l.Kind) {
			errs = append(errs, invalid("git.links", "kind must be one of: "+strings.Join(allowedLinkKinds, ", ")))
			break
		}
		if err := validateHTTPURL("git.links", l.URL, MaxExternalURLLen); err != nil {
			errs = append(errs, err)
			break
		}
		if len(l.Label) > MaxLinkLabelLen || strings.ContainsFunc(l.Label, unicode.IsControl) {
			errs = append(errs, invalid("git.links", "label must be at most 80 printable characters"))
			break
		}
	}
	return errors.Join(errs...)
}

func validCommitSHA(s string) bool {
	if len(s) < 7 || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

func validateHTTPURL(field, raw string, maxLen int) error {
	if raw == "" || len(raw) > maxLen {
		return invalid(field, fmt.Sprintf("url must be 1 to %d characters", maxLen))
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return invalid(field, "url must be an http or https address")
	}
	return nil
}

// OverlappingFiles returns the sorted unique paths present in both a and b.
func OverlappingFiles(a, b []string) []string {
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(a))
	for _, p := range a {
		if p = strings.TrimSpace(p); p != "" {
			set[p] = struct{}{}
		}
	}
	var out []string
	seen := map[string]struct{}{}
	for _, p := range b {
		p = strings.TrimSpace(p)
		if _, ok := set[p]; ok {
			if _, dup := seen[p]; !dup {
				seen[p] = struct{}{}
				out = append(out, p)
			}
		}
	}
	slices.Sort(out)
	return out
}
