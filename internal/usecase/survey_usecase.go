package usecase

import "github.com/Moadm-harness/BE.moadm/internal/domain/survey"

// SurveyUsecase serves the survey catalog and previews compositions without saving them.
type SurveyUsecase struct {
	survey *survey.Survey
}

// NewSurveyUsecase returns a SurveyUsecase over s.
func NewSurveyUsecase(s *survey.Survey) *SurveyUsecase {
	return &SurveyUsecase{survey: s}
}

// Survey returns the current catalog.
func (u *SurveyUsecase) Survey() *survey.Survey {
	return u.survey
}

// Preview composes answers without storing anything.
func (u *SurveyUsecase) Preview(answers survey.Answers) (survey.Composition, error) {
	return u.survey.Compose(answers)
}
