package cli

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/cli/cmdutil"
)

const (
	gitProbeTimeout = 2 * time.Second
	maxGitFilesCap  = 30
)

// gitSnapshot holds what the CLI automatically discovers from the local git repo.
type gitSnapshot struct {
	Branch string
	Info   *apitypes.GitInfo
}

// captureGitSnapshot inspects the git repository in dir (empty = current dir)
// with a hard 2-second timeout. When dir is not a git repo or git is absent,
// it returns an empty snapshot without error.
func captureGitSnapshot(parentCtx context.Context, dir string) gitSnapshot {
	ctx, cancel := context.WithTimeout(parentCtx, gitProbeTimeout)
	defer cancel()

	runGit := func(args ...string) (string, bool) {
		cmd := exec.CommandContext(ctx, "git", args...)
		if dir != "" {
			cmd.Dir = dir
		}
		out, err := cmd.Output()
		if err != nil {
			return "", false
		}
		return strings.TrimSpace(string(out)), true
	}

	if ok, _ := runGit("rev-parse", "--is-inside-work-tree"); ok != "true" {
		return gitSnapshot{}
	}

	var snap gitSnapshot
	if br, ok := runGit("rev-parse", "--abbrev-ref", "HEAD"); ok && br != "" && br != "HEAD" {
		snap.Branch = br
	}
	head, hasHead := runGit("rev-parse", "--short=12", "HEAD")
	if !hasHead || head == "" {
		return snap
	}
	info := &apitypes.GitInfo{HeadCommit: head}

	// Discover base commit against common default branch names or upstream.
	var baseRef string
	for _, cand := range []string{"@{u}", "origin/prime", "prime", "origin/main", "main", "origin/master", "master"} {
		if mb, ok := runGit("merge-base", "HEAD", cand); ok && mb != "" {
			baseRef = mb
			if short, ok := runGit("rev-parse", "--short=12", mb); ok && short != "" {
				info.BaseCommit = short
			}
			break
		}
	}

	if baseRef != "" {
		if cntStr, ok := runGit("rev-list", "--count", baseRef+"..HEAD"); ok {
			if n, err := strconv.Atoi(cntStr); err == nil && n >= 0 {
				info.CommitCount = n
			}
		}
		if stat, ok := runGit("diff", "--numstat", baseRef+"..HEAD"); ok && stat != "" {
			add, del, files := parseNumstat(stat)
			info.Additions = add
			info.Deletions = del
			info.FilesTouched = files
		}
	}
	// If working tree has uncommitted changes and diff against base found nothing, capture working tree files.
	if len(info.FilesTouched) == 0 {
		if stat, ok := runGit("diff", "--numstat", "HEAD"); ok && stat != "" {
			add, del, files := parseNumstat(stat)
			info.Additions += add
			info.Deletions += del
			info.FilesTouched = files
		}
	}
	snap.Info = info
	return snap
}

func parseNumstat(raw string) (additions, deletions int, files []string) {
	seen := map[string]struct{}{}
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		if a, err := strconv.Atoi(parts[0]); err == nil {
			additions += a
		}
		if d, err := strconv.Atoi(parts[1]); err == nil {
			deletions += d
		}
		path := strings.TrimSpace(parts[2])
		if path != "" {
			if _, ok := seen[path]; !ok && len(files) < maxGitFilesCap {
				seen[path] = struct{}{}
				files = append(files, path)
			}
		}
	}
	return additions, deletions, files
}

// parseExternalLinks parses repeatable --link kind=url[:label] or kind=url flags.
// Supported forms: "review=https://...", "ci=https://...", or "https://..." (defaults to kind=other).
func parseExternalLinks(raw []string) ([]apitypes.ExternalLink, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	allowed := []string{"review", "commit", "ci", "preview", "other"}
	out := make([]apitypes.ExternalLink, 0, len(raw))
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		kind := "other"
		rest := item
		if k, v, ok := strings.Cut(item, "="); ok && !strings.Contains(k, "://") {
			kind = strings.ToLower(strings.TrimSpace(k))
			rest = strings.TrimSpace(v)
		}
		if err := oneOf("link kind", kind, allowed...); err != nil {
			return nil, err
		}
		label := ""
		if u, lbl, ok := strings.Cut(rest, "|"); ok {
			rest = strings.TrimSpace(u)
			label = strings.TrimSpace(lbl)
		}
		if !strings.HasPrefix(rest, "http://") && !strings.HasPrefix(rest, "https://") {
			return nil, cmdutil.Usagef("--link %q: URL must start with http:// or https://", item)
		}
		out = append(out, apitypes.ExternalLink{Kind: kind, URL: rest, Label: label})
	}
	return out, nil
}

// mergeGitLinks merges extra links into base (creating a GitInfo if needed),
// deduplicating by (kind, url).
func mergeGitLinks(base *apitypes.GitInfo, extra []apitypes.ExternalLink) *apitypes.GitInfo {
	if len(extra) == 0 {
		return base
	}
	out := &apitypes.GitInfo{}
	if base != nil {
		*out = *base
		out.Links = append([]apitypes.ExternalLink(nil), base.Links...)
	}
	for _, nl := range extra {
		found := false
		for i, cur := range out.Links {
			if cur.Kind == nl.Kind && cur.URL == nl.URL {
				if nl.Label != "" {
					out.Links[i].Label = nl.Label
				}
				found = true
				break
			}
		}
		if !found {
			out.Links = append(out.Links, nl)
		}
	}
	return out
}
