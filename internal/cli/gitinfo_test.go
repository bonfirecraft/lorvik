package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
)

func TestParseExternalLinksAndMerge(t *testing.T) {
	t.Parallel()
	links, err := parseExternalLinks([]string{
		"review=https://example.com/pr/12|PR #12",
		"ci=https://ci.example.com/run/9",
		"https://preview.example.com/app",
	})
	if err != nil {
		t.Fatalf("parseExternalLinks: %v", err)
	}
	if len(links) != 3 {
		t.Fatalf("len = %d, want 3", len(links))
	}
	if links[0].Kind != "review" || links[0].Label != "PR #12" || links[2].Kind != "other" {
		t.Errorf("links = %+v", links)
	}

	if _, err := parseExternalLinks([]string{"review=ftp://bad.example.com"}); err == nil {
		t.Errorf("expected ftp URL to fail")
	}

	merged := mergeGitLinks(&apitypes.GitInfo{Links: []apitypes.ExternalLink{{Kind: "review", URL: "https://example.com/pr/12"}}}, links)
	if len(merged.Links) != 3 || merged.Links[0].Label != "PR #12" {
		t.Errorf("merged links = %+v", merged.Links)
	}
}

func TestCaptureGitSnapshot(t *testing.T) {
	t.Parallel()
	// Non-git directory returns empty snapshot without error.
	empty := captureGitSnapshot(t.Context(), t.TempDir())
	if empty.Branch != "" || empty.Info != nil {
		t.Errorf("non-git dir = %+v, want empty", empty)
	}

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("init", "-b", "main")
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o600)
	run("add", "a.txt")
	run("commit", "-m", "init")
	run("checkout", "-b", "feat-x")
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\n"), 0o600)
	run("add", "a.txt")
	run("commit", "-m", "feat")

	snap := captureGitSnapshot(t.Context(), dir)
	if snap.Branch != "feat-x" {
		t.Errorf("branch = %q, want feat-x", snap.Branch)
	}
	if snap.Info == nil || snap.Info.CommitCount != 1 || snap.Info.Additions != 1 || !slices.Equal(snap.Info.FilesTouched, []string{"a.txt"}) {
		t.Errorf("git info = %+v", snap.Info)
	}
}
