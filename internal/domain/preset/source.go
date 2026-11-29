package preset

import "io"

// StagedFile is an uploaded file kept in temporary storage until it is committed or discarded.
type StagedFile interface {
	Size() int64
	SHA256() string
	ReaderAt() io.ReaderAt
	Commit(name string) error
	Discard()
}

// RepoSource names a public GitHub repository and an optional branch or tag.
type RepoSource struct {
	Owner string
	Repo  string
	Ref   string
}
