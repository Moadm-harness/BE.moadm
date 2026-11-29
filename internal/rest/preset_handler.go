package rest

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// PresetHandler serves listing, submission, and download of presets.
type PresetHandler struct {
	presets   *usecase.PresetUsecase
	downloads *usecase.PresetDownloadUsecase
	log       *slog.Logger
}

// NewPresetHandler returns a PresetHandler.
func NewPresetHandler(presets *usecase.PresetUsecase, downloads *usecase.PresetDownloadUsecase, log *slog.Logger) *PresetHandler {
	return &PresetHandler{presets: presets, downloads: downloads, log: log}
}

// Create handles POST /v1/presets (multipart).
func (h *PresetHandler) Create(w http.ResponseWriter, r *http.Request) {
	extendDeadlines(w, r, h.log, submitTimeout, submitTimeout)
	form, err := readSubmission(r, h.presets.StageUpload)
	if err != nil {
		respondError(w, r, h.log, err)
		return
	}
	in, err := form.newPreset()
	if err != nil {
		form.discard()
		respondError(w, r, h.log, err)
		return
	}
	d, err := h.presets.Create(r.Context(), httpx.AccountID(r.Context()), in)
	if err != nil {
		respondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, toMyPresetResponse(d))
}

// SubmitVersion handles POST /v1/presets/{presetId}/versions (multipart).
func (h *PresetHandler) SubmitVersion(w http.ResponseWriter, r *http.Request) {
	extendDeadlines(w, r, h.log, submitTimeout, submitTimeout)
	id, err := presetIDFrom(r)
	if err != nil {
		respondError(w, r, h.log, err)
		return
	}
	sellerID := httpx.AccountID(r.Context())
	if err := h.presets.CheckSubmittable(r.Context(), sellerID, id); err != nil {
		respondError(w, r, h.log, err)
		return
	}
	form, err := readSubmission(r, h.presets.StageUpload)
	if err != nil {
		respondError(w, r, h.log, err)
		return
	}
	src, err := form.source()
	if err != nil {
		form.discard()
		respondError(w, r, h.log, err)
		return
	}
	d, err := h.presets.SubmitVersion(r.Context(), sellerID, id, src)
	if err != nil {
		respondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, toMyPresetResponse(d))
}

// Update handles PATCH /v1/presets/{presetId}. A missing or null field keeps the stored value.
func (h *PresetHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := presetIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	var req presetPatchRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	ch, err := changesFrom(req)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	d, err := h.presets.Update(r.Context(), httpx.AccountID(r.Context()), id, ch)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toMyPresetResponse(d))
}

// Delete handles DELETE /v1/presets/{presetId}.
func (h *PresetHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := presetIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	if err := h.presets.Delete(r.Context(), httpx.AccountID(r.Context()), id); err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.NoContent(w)
}

// ListPublic handles GET /v1/presets.
func (h *PresetHandler) ListPublic(w http.ResponseWriter, r *http.Request) {
	page, err := pageFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	items, next, err := h.presets.ListPublic(r.Context(), page)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toPresetListResponse(items, next))
}

// GetPublic handles GET /v1/presets/{presetId}.
func (h *PresetHandler) GetPublic(w http.ResponseWriter, r *http.Request) {
	id, err := presetIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	p, err := h.presets.GetPublic(r.Context(), id)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toPresetResponse(p))
}

// ListMine handles GET /v1/account/presets.
func (h *PresetHandler) ListMine(w http.ResponseWriter, r *http.Request) {
	page, err := pageFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	items, next, err := h.presets.ListMine(r.Context(), httpx.AccountID(r.Context()), page)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toMyPresetListResponse(items, next))
}

// Download handles GET /v1/presets/{presetId}/download.
func (h *PresetHandler) Download(w http.ResponseWriter, r *http.Request) {
	extendDeadlines(w, r, h.log, 0, downloadWriteTimeout)
	id, err := presetIDFrom(r)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	f, err := h.downloads.Download(r.Context(), httpx.AccountID(r.Context()), id)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	serveZip(w, r, f)
}

func changesFrom(req presetPatchRequest) (preset.Changes, error) {
	if req.Title == nil && req.Description == nil && req.PriceKrw == nil && req.Listed == nil {
		return preset.Changes{}, httpx.ErrInvalidRequest
	}
	ch := preset.Changes{Listed: req.Listed}
	if req.Title != nil {
		t, err := preset.NewTitle(*req.Title)
		if err != nil {
			return preset.Changes{}, err
		}
		s := t.String()
		ch.Title = &s
	}
	if req.Description != nil {
		d, err := preset.NewDescription(*req.Description)
		if err != nil {
			return preset.Changes{}, err
		}
		s := d.String()
		ch.Description = &s
	}
	if req.PriceKrw != nil {
		p, err := preset.NewPrice(*req.PriceKrw)
		if err != nil {
			return preset.Changes{}, err
		}
		krw := p.Krw()
		ch.PriceKrw = &krw
	}
	return ch, nil
}

// Why: the file name is built only from a server-made UUID, so the header cannot carry user input.
func serveZip(w http.ResponseWriter, r *http.Request, f usecase.File) {
	defer func() { _ = f.Content.Close() }()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+f.BaseName+`.zip"`)
	w.Header().Set("ETag", `"`+f.SHA256+`"`)
	http.ServeContent(w, r, "", f.ModTime, f.Content)
}

// Why: a client that hung up needs no answer and no error log; a failed GitHub or Paddle call is logged because RespondError skips known errors.
func respondError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	switch {
	case r.Context().Err() != nil && errors.Is(err, context.Canceled):
		err = httpx.ErrInvalidRequest
	case errors.Is(err, preset.ErrUpstreamFailed), errors.Is(err, purchase.ErrPaymentFailed):
		log.WarnContext(r.Context(), "upstream request failed", "path", r.URL.Path, "error", err)
	}
	httpx.RespondError(w, r, log, err)
}
