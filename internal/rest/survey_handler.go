package rest

import (
	"log/slog"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/rest/httpx"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

// SurveyHandler serves the survey and composition previews.
type SurveyHandler struct {
	surveys *usecase.SurveyUsecase
	view    surveyResponse
	log     *slog.Logger
}

// NewSurveyHandler returns a SurveyHandler. The survey body is built once because the catalog does not change.
func NewSurveyHandler(surveys *usecase.SurveyUsecase, log *slog.Logger) *SurveyHandler {
	return &SurveyHandler{surveys: surveys, view: toSurveyResponse(surveys.Survey()), log: log}
}

// Get handles GET /v1/survey.
func (h *SurveyHandler) Get(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, h.view)
}

// Preview handles POST /v1/kits/preview. Nothing is stored.
func (h *SurveyHandler) Preview(w http.ResponseWriter, r *http.Request) {
	var req previewRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	answers, err := answersFrom(req.Answers)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	c, err := h.surveys.Preview(answers)
	if err != nil {
		httpx.RespondError(w, r, h.log, err)
		return
	}
	httpx.JSON(w, http.StatusOK, toCompositionResponse(c))
}
