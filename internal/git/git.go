package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
)

// Repo runs git commands against a working directory.
type Repo struct {
	Dir string
}

// New returns a git helper rooted at dir.
func New(dir string) *Repo {
	return &Repo{Dir: dir}
}

func (r *Repo) exec(ctx context.Context, args ...string) (stdout, stderr string, exitCode *int, err error) {
	fullArgs := append([]string{"-C", r.Dir}, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_EDITOR=true",
		"LC_ALL=C",
	)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	if runErr == nil {
		code := 0
		return outBuf.String(), errBuf.String(), &code, nil
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		code := exitErr.ExitCode()
		return outBuf.String(), errBuf.String(), &code, runErr
	}
	return outBuf.String(), errBuf.String(), nil, runErr
}

// IsRepo reports whether the directory is inside a Git work tree.
func (r *Repo) IsRepo(ctx context.Context) bool {
	out, _, _, err := r.exec(ctx, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

// Head returns the current HEAD commit hash, or an empty string when the
// directory is not a Git repository or has no commits yet.
func (r *Repo) Head(ctx context.Context) string {
	out, _, _, err := r.exec(ctx, "rev-parse", "HEAD")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// PullRebase runs git pull --rebase and returns the combined command output,
// exit code, and error.
func (r *Repo) PullRebase(ctx context.Context) (string, *int, error) {
	stdout, stderr, code, err := r.exec(ctx, "pull", "--rebase")
	output := strings.TrimSpace(joinOutput(stdout, stderr))
	return output, code, err
}

// DiffSummary describes changes between the recorded pre-run commit and the
// current working tree, including commits made by the agent and untracked
// files. Internal Baton data is excluded.
func (r *Repo) DiffSummary(ctx context.Context, before string) string {
	return r.DiffSummaryExcluding(ctx, before, nil)
}

// DiffSummaryExcluding is DiffSummary with a baseline list of untracked files
// that already existed before the run; those are omitted from the report.
func (r *Repo) DiffSummaryExcluding(ctx context.Context, before string, baseline []string) string {
	if !r.IsRepo(ctx) {
		return ""
	}

	var stat string
	if before != "" {
		out, _, _, err := r.exec(ctx, "diff", "--stat", before)
		if err == nil {
			stat = strings.TrimSpace(out)
		}
	}
	if stat == "" {
		out, _, _, err := r.exec(ctx, "diff", "--stat")
		if err == nil {
			stat = strings.TrimSpace(out)
		}
	}

	parts := make([]string, 0, 2)
	if stat != "" {
		parts = append(parts, stat)
	}

	baselineSet := make(map[string]struct{}, len(baseline))
	for _, path := range baseline {
		baselineSet[path] = struct{}{}
	}
	if out, _, _, err := r.exec(ctx, "ls-files", "--others", "--exclude-standard"); err == nil {
		var untracked []string
		for _, line := range strings.Split(out, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || isInternalPath(line) {
				continue
			}
			if _, existed := baselineSet[line]; existed {
				continue
			}
			untracked = append(untracked, line)
		}
		if len(untracked) > 0 {
			var b strings.Builder
			b.WriteString("Untracked files:\n")
			for _, path := range untracked {
				b.WriteString("  ")
				b.WriteString(path)
				b.WriteString("\n")
			}
			parts = append(parts, strings.TrimSpace(b.String()))
		}
	}

	summary := strings.TrimSpace(strings.Join(parts, "\n"))
	const maxSummary = 12000
	if len(summary) > maxSummary {
		summary = summary[:maxSummary] + "\n... (diff summary truncated)"
	}
	return summary
}

// UntrackedFiles lists untracked files in the work tree, excluding internal
// Baton data.
func (r *Repo) UntrackedFiles(ctx context.Context) []string {
	out, _, _, err := r.exec(ctx, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil
	}
	var files []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || isInternalPath(line) {
			continue
		}
		files = append(files, line)
	}
	return files
}

func isInternalPath(path string) bool {
	clean := strings.TrimPrefix(path, "./")
	return clean == ".baton" || strings.HasPrefix(clean, ".baton/")
}

func joinOutput(stdout, stderr string) string {
	stdout = strings.TrimSpace(stdout)
	stderr = strings.TrimSpace(stderr)
	switch {
	case stdout == "":
		return stderr
	case stderr == "":
		return stdout
	default:
		return stdout + "\n" + stderr
	}
}
