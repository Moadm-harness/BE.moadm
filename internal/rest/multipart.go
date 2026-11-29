package rest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

const (
	fieldTitle       = "title"
	fieldDescription = "description"
	fieldPrice       = "priceKrw"
	fieldSourceType  = "sourceType"
	fieldRepoURL     = "repoUrl"
	fieldRepoRef     = "repoRef"
	fieldFile        = "file"

	maxSubmissionParts = 10
	maxTextPartBytes   = 64 << 10

	submitTimeout        = 120 * time.Second
	downloadWriteTimeout = 10 * time.Minute
)

type stageFunc func(ctx context.Context, r io.Reader) (preset.StagedFile, error)

type submissionForm struct {
	fields map[string]string
	file   preset.StagedFile
}

// Why: parts arrive in any order and a stream cannot be read twice, so the file part is staged the moment it arrives.
func readSubmission(r *http.Request, stage stageFunc) (*submissionForm, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, httpx.ErrInvalidRequest
	}
	form := &submissionForm{fields: map[string]string{}}
	for parts := 0; ; parts++ {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return form, nil
		}
		if err != nil {
			form.discard()
			return nil, bodyError(err)
		}
		if parts == maxSubmissionParts {
			_ = part.Close()
			form.discard()
			return nil, httpx.ErrInvalidRequest
		}
		err = form.add(r.Context(), part.FormName(), part, stage)
		_ = part.Close()
		if err != nil {
			form.discard()
			return nil, err
		}
	}
}

func (f *submissionForm) add(ctx context.Context, name string, part io.Reader, stage stageFunc) error {
	if name == fieldFile {
		if f.file != nil {
			return httpx.ErrInvalidRequest
		}
		src := &readTracker{r: part}
		staged, err := stage(ctx, src)
		if err != nil {
			if src.err != nil {
				return bodyError(src.err)
			}
			return err
		}
		f.file = staged
		return nil
	}
	value, err := io.ReadAll(io.LimitReader(part, maxTextPartBytes+1))
	if err != nil {
		return bodyError(err)
	}
	if len(value) > maxTextPartBytes {
		return httpx.ErrInvalidRequest
	}
	if _, dup := f.fields[name]; dup {
		return httpx.ErrInvalidRequest
	}
	f.fields[name] = string(value)
	return nil
}

func (f *submissionForm) discard() {
	if f.file != nil {
		f.file.Discard()
		f.file = nil
	}
}

func (f *submissionForm) newPreset() (usecase.NewPreset, error) {
	title, err := preset.NewTitle(f.fields[fieldTitle])
	if err != nil {
		return usecase.NewPreset{}, err
	}
	description, err := preset.NewDescription(f.fields[fieldDescription])
	if err != nil {
		return usecase.NewPreset{}, err
	}
	price, err := preset.ParsePrice(f.fields[fieldPrice])
	if err != nil {
		return usecase.NewPreset{}, err
	}
	src, err := f.source()
	if err != nil {
		return usecase.NewPreset{}, err
	}
	return usecase.NewPreset{Title: title, Description: description, Price: price, Source: src}, nil
}

// Why: a field that does not belong to the source type is ignored; an unused uploaded file is removed at once.
func (f *submissionForm) source() (usecase.Source, error) {
	raw := f.fields[fieldSourceType]
	if raw == "" {
		return usecase.Source{}, httpx.ErrInvalidRequest
	}
	sourceType, err := preset.ParseSourceType(raw)
	if err != nil {
		return usecase.Source{}, err
	}
	if sourceType == preset.SourceZip {
		if f.file == nil {
			return usecase.Source{}, httpx.ErrInvalidRequest
		}
		return usecase.Source{Type: preset.SourceZip, Upload: f.file}, nil
	}
	f.discard()
	repoURL := f.fields[fieldRepoURL]
	if repoURL == "" {
		return usecase.Source{}, httpx.ErrInvalidRequest
	}
	repo, err := preset.NewRepoSource(repoURL, f.fields[fieldRepoRef])
	if err != nil {
		return usecase.Source{}, err
	}
	return usecase.Source{Type: preset.SourceGit, Repo: repo}, nil
}

// Why: a failed read of the request body is the client's fault (413 or 400), but a failed write to storage is ours (500).
type readTracker struct {
	r   io.Reader
	err error
}

func (t *readTracker) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		t.err = err
	}
	return n, err
}

func bodyError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return preset.ErrFileTooLarge
	}
	return httpx.ErrInvalidRequest
}

// Why: the server's 10s read and 15s write limits are too short for a 50MB transfer, so only these handlers get longer ones.
func extendDeadlines(w http.ResponseWriter, r *http.Request, log *slog.Logger, read, write time.Duration) {
	rc := http.NewResponseController(w)
	now := time.Now()
	if read > 0 {
		logDeadlineError(r, log, rc.SetReadDeadline(now.Add(read)))
	}
	if write > 0 {
		logDeadlineError(r, log, rc.SetWriteDeadline(now.Add(write)))
	}
}

func logDeadlineError(r *http.Request, log *slog.Logger, err error) {
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		log.WarnContext(r.Context(), "extend connection deadline", "path", r.URL.Path, "error", err)
	}
}
