package browserws

import (
	"context"
	"errors"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type gitCommit struct {
	Hash      string `json:"hash"`
	ShortHash string `json:"short_hash"`
	Subject   string `json:"subject"`
}

type gitInfo struct {
	RepositoryName string     `json:"repository_name"`
	WebURL         string     `json:"web_url"`
	Branch         string     `json:"branch"`
	Detached       bool       `json:"detached"`
	Commit         *gitCommit `json:"commit"`
}

func readGitInfo(ctx context.Context, directory, root string) (gitInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	info := gitInfo{RepositoryName: filepath.Base(root)}
	branch, err := readGit(ctx, directory, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return info, err
		}
		info.Detached = true
	} else {
		info.Branch = strings.TrimSpace(branch)
	}
	// for-each-ref succeeds with no rows for an unborn branch. Other failures
	// remain errors instead of being mistaken for an empty repository.
	hasCommit := info.Detached
	if !hasCommit {
		refs, err := readGit(ctx, directory, "for-each-ref", "--count=1", "--format=%(objectname)", "refs/heads/"+info.Branch)
		if err != nil {
			return info, err
		}
		hasCommit = strings.TrimSpace(refs) != ""
	}
	if hasCommit {
		output, err := readGit(ctx, directory, "log", "-1", "--no-show-signature", "--format=%H%x00%h%x00%s", "HEAD", "--")
		if err != nil {
			return info, err
		}
		parts := strings.SplitN(strings.TrimSuffix(output, "\n"), "\x00", 3)
		if len(parts) != 3 {
			return info, errors.New("invalid_git_commit")
		}
		info.Commit = &gitCommit{Hash: parts[0], ShortHash: parts[1], Subject: parts[2]}
	}
	remotes, err := readGit(ctx, directory, "remote")
	if err != nil {
		return info, err
	}
	names := strings.Fields(remotes)
	if len(names) == 0 {
		return info, nil
	}
	remote := names[0]
	for _, name := range names {
		if name == "origin" {
			remote = name
			break
		}
	}
	address, err := readGit(ctx, directory, "config", "--get", "remote."+remote+".url")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return info, nil
		}
		return info, err
	}
	if name, webURL := gitWebURL(strings.TrimSpace(address)); webURL != "" {
		info.RepositoryName, info.WebURL = name, webURL
	}
	return info, nil
}

// Return a browser link only, never the original remote with credentials or a
// local filesystem path. SSH clone addresses are mapped to HTTPS web URLs.
func gitWebURL(address string) (string, string) {
	if !strings.Contains(address, "://") {
		at, colon := strings.Index(address, "@"), strings.Index(address, ":")
		if at < 0 || colon <= at || strings.ContainsAny(address[:colon], "/\\") {
			return "", ""
		}
		address = "ssh://" + address[:colon] + "/" + address[colon+1:]
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return "", ""
	}
	switch u.Scheme {
	case "http", "https":
	case "ssh":
		u.Scheme = "https"
		u.Host = u.Hostname()
		if strings.Contains(u.Host, ":") {
			u.Host = "[" + u.Host + "]"
		}
	default:
		return "", ""
	}
	u.User, u.RawQuery, u.Fragment, u.RawFragment, u.RawPath, u.ForceQuery = nil, "", "", "", "", false
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), ".git")
	name := strings.Trim(u.Path, "/")
	if name == "" {
		return "", ""
	}
	return name, u.String()
}
