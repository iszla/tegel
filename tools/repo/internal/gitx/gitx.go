// Package gitx is a thin wrapper over the git CLI with the queries the
// release tooling needs.
package gitx

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"golang.org/x/mod/semver"
)

// Git runs git commands in Dir.
type Git struct {
	Dir string
}

// New returns a Git rooted at dir.
func New(dir string) Git { return Git{Dir: dir} }

// Run executes git with args, discarding output.
func (g Git) Run(args ...string) error {
	_, err := g.Output(args...)
	return err
}

// Output executes git with args and returns stdout.
func (g Git) Output(args ...string) (string, error) {
	cmd := exec.CommandContext(context.Background(), "git", args...)
	cmd.Dir = g.Dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// Tag creates a lightweight tag at HEAD.
func (g Git) Tag(name string) error { return g.Run("tag", name) }

// LatestTag returns the highest released (non-prerelease) version among tags
// named prefix+version, or "" if there is none.
func (g Git) LatestTag(prefix string) (string, error) {
	out, err := g.Output("tag", "--list", prefix+"v*")
	if err != nil {
		return "", err
	}
	best := ""
	for line := range strings.FieldsSeq(out) {
		v := strings.TrimPrefix(line, prefix)
		if strings.Contains(v, "/") || !semver.IsValid(v) || semver.Prerelease(v) != "" {
			continue
		}
		if best == "" || semver.Compare(v, best) > 0 {
			best = v
		}
	}
	return best, nil
}

const sep = "\x00"

// CommitsSince returns the full messages of commits after ref (all history
// if ref is empty) that touch dir, ignoring changes under exclude.
func (g Git) CommitsSince(ref, dir string, exclude []string) ([]string, error) {
	args := []string{"log", "--format=%B" + "%x00"}
	if ref != "" {
		args = append(args, ref+"..HEAD")
	}
	args = append(args, "--", dir)
	for _, e := range exclude {
		args = append(args, ":(exclude)"+e)
	}
	out, err := g.Output(args...)
	if err != nil {
		return nil, err
	}
	var msgs []string
	for m := range strings.SplitSeq(out, sep) {
		if m = strings.TrimSpace(m); m != "" {
			msgs = append(msgs, m)
		}
	}
	return msgs, nil
}

// ChangedFiles lists files changed on HEAD since it diverged from base, sorted.
func (g Git) ChangedFiles(base string) ([]string, error) {
	out, err := g.Output("diff", "--name-only", base+"...HEAD")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

// IsClean reports whether the working tree has no changes or untracked files.
func (g Git) IsClean() (bool, error) {
	out, err := g.Output("status", "--porcelain")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) == "", nil
}
