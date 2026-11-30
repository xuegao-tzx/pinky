package gitlabhook

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Checkout clones or updates the merge request source into dir and checks
// out sha when set. repoURL must be an https Git URL; token may be empty.
func Checkout(ctx context.Context, repoURL, token, branch, sha, dir string) error {
	repoURL = strings.TrimSpace(repoURL)
	if repoURL == "" {
		return fmt.Errorf("automation cr: empty clone url")
	}
	if token != "" && strings.HasPrefix(repoURL, "https://") {
		u, err := url.Parse(repoURL)
		if err != nil {
			return err
		}
		u.User = url.UserPassword("oauth2", token)
		repoURL = u.String()
	}
	branch = strings.TrimSpace(branch)
	sha = strings.TrimSpace(sha)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	args := []string{"clone", "--depth", "50", repoURL, dir}
	if branch != "" {
		args = []string{"clone", "--depth", "50", "--branch", branch, repoURL, dir}
	}
	if err := runGit(ctx, "", token, args...); err != nil {
		return err
	}
	if sha != "" {
		if err := runGit(ctx, dir, token, "fetch", "origin", sha); err != nil {
			return err
		}
		if err := runGit(ctx, dir, token, "checkout", sha); err != nil {
			return err
		}
	}
	return nil
}

func runGit(ctx context.Context, dir, redact string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(out))
		if text == "" {
			text = err.Error()
		}
		text = sanitizeGitOutput(text, redact)
		return fmt.Errorf("git %s: %s", sanitizeGitArgs(args), text)
	}
	return nil
}

// MergeSource reads the MR's source branch and tip SHA.
func (c *Client) MergeSource(ctx context.Context, iid int) (branch, sha string, err error) {
	var mr struct {
		SourceBranch string `json:"source_branch"`
		SHA          string `json:"sha"`
	}
	if err := c.get(ctx, fmt.Sprintf("/merge_requests/%d", iid), &mr); err != nil {
		return "", "", err
	}
	return strings.TrimSpace(mr.SourceBranch), strings.TrimSpace(mr.SHA), nil
}

// RepoCloneURL is the project's https clone URL.
func (c *Client) RepoCloneURL(ctx context.Context) (string, error) {
	var proj struct {
		HTTPURLToRepo string `json:"http_url_to_repo"`
	}
	if err := c.get(ctx, "", &proj); err != nil {
		return "", err
	}
	if u := strings.TrimSpace(proj.HTTPURLToRepo); u != "" {
		return u, nil
	}
	return "", fmt.Errorf("gitlab: no http_url_to_repo")
}
