package preset

import (
	"io"
	"regexp"
	"strings"
)

// StagedFile is an uploaded file kept in temporary storage until it is committed or discarded.
type StagedFile interface {
	Size() int64
	SHA256() string
	ReaderAt() io.ReaderAt
	Commit(name string) error
	Discard()
}

// SourceType is how a seller hands in the preset file.
type SourceType string

const (
	SourceZip SourceType = "zip"
	SourceGit SourceType = "git"
)

// ParseSourceType accepts "zip" and "git". Any other value, "ai_kit" included, gives ErrUnsupportedSourceType.
func ParseSourceType(raw string) (SourceType, error) {
	switch t := SourceType(raw); t {
	case SourceZip, SourceGit:
		return t, nil
	}
	return "", ErrUnsupportedSourceType
}

// RepoSource names a public GitHub repository and an optional branch or tag.
type RepoSource struct {
	Owner string
	Repo  string
	Ref   string
}

const githubURLPrefix = "https://github.com/"

var (
	repoURLPattern  = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(\.git)?/?$`)
	repoNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	repoRefPattern  = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,200}$`)
)

// NewRepoSource parses a https://github.com/{owner}/{repo} URL and an optional branch or tag.
func NewRepoSource(rawURL, rawRef string) (RepoSource, error) {
	m := repoURLPattern.FindStringSubmatch(strings.TrimSpace(rawURL))
	if m == nil {
		return RepoSource{}, ErrInvalidRepository
	}
	src := RepoSource{Owner: m[1], Repo: m[2], Ref: strings.TrimSpace(rawRef)}
	if err := src.Validate(); err != nil {
		return RepoSource{}, err
	}
	return src, nil
}

// Validate checks the owner, the repository name, and the ref against the allowed characters.
func (s RepoSource) Validate() error {
	if !validRepoName(s.Owner) || !validRepoName(s.Repo) {
		return ErrInvalidRepository
	}
	if s.Ref != "" && (!repoRefPattern.MatchString(s.Ref) || strings.Contains(s.Ref, "..")) {
		return ErrInvalidRepository
	}
	return nil
}

// URL returns the canonical repository address.
func (s RepoSource) URL() string {
	return githubURLPrefix + s.Owner + "/" + s.Repo
}

func validRepoName(s string) bool {
	return s != "." && s != ".." && repoNamePattern.MatchString(s)
}
