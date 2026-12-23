package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "README.md")
	runGit(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

func TestRepoHelpers(t *testing.T) {
	ctx := context.Background()
	dir := initRepo(t)
	repo := New(dir)

	if !repo.IsRepo(ctx) {
		t.Fatal("IsRepo = false in a git repository")
	}
	if New(t.TempDir()).IsRepo(ctx) {
		t.Fatal("IsRepo = true outside a git repository")
	}

	before := repo.Head(ctx)
	if len(before) < 7 {
		t.Fatalf("unexpected HEAD %q", before)
	}

	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\nworld\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("new file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".baton"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".baton", "baton.db"), []byte("internal"), 0o644); err != nil {
		t.Fatal(err)
	}

	summary := repo.DiffSummary(ctx, before)
	if !strings.Contains(summary, "README.md") {
		t.Fatalf("diff summary missing tracked file:\n%s", summary)
	}
	if !strings.Contains(summary, "new.txt") {
		t.Fatalf("diff summary missing untracked file:\n%s", summary)
	}
	if strings.Contains(summary, ".baton") {
		t.Fatalf("diff summary includes internal directory:\n%s", summary)
	}

	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "agent change")
	after := repo.Head(ctx)
	if after == before {
		t.Fatal("HEAD did not change after commit")
	}
	summary = repo.DiffSummary(ctx, before)
	if !strings.Contains(summary, "README.md") || !strings.Contains(summary, "new.txt") {
		t.Fatalf("diff summary after commit missing files:\n%s", summary)
	}

	if _, _, err := repo.PullRebase(ctx); err == nil {
		t.Fatal("PullRebase succeeded without a remote")
	}
}
