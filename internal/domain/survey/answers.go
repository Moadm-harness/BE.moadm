package survey

import (
	"errors"
	"slices"
	"strings"
)

var ErrInvalidAnswers = errors.New("invalid answers")

const (
	ReasonUnknownQuestion = "unknown_question"
	ReasonUnknownOption   = "unknown_option"
	ReasonRequired        = "required"
	ReasonTooMany         = "too_many"
	ReasonDuplicate       = "duplicate"
	ReasonHidden          = "hidden"
)

// Answers maps a question ID to the selected option IDs.
type Answers map[string][]string

// AnswerDetail is one answer validation failure.
type AnswerDetail struct {
	QuestionID string
	Reason     string
}

// AnswersError lists every answer validation failure.
type AnswersError struct {
	Details []AnswerDetail
}

func (e *AnswersError) Error() string {
	parts := make([]string, 0, len(e.Details))
	for _, d := range e.Details {
		parts = append(parts, d.QuestionID+":"+d.Reason)
	}
	return ErrInvalidAnswers.Error() + ": " + strings.Join(parts, ", ")
}

func (e *AnswersError) Unwrap() error {
	return ErrInvalidAnswers
}

// ValidateAnswers checks answers against the catalog.
func (s *Survey) ValidateAnswers(answers Answers) error {
	visible := s.visibility(answers)
	var details []AnswerDetail
	for i, q := range s.Questions {
		if reason := s.problem(i, q, answers[q.ID], visible[i]); reason != "" {
			details = append(details, AnswerDetail{QuestionID: q.ID, Reason: reason})
		}
	}
	var unknown []string
	for id := range answers {
		if _, ok := s.idx.question[id]; !ok {
			unknown = append(unknown, id)
		}
	}
	slices.Sort(unknown)
	for _, id := range unknown {
		details = append(details, AnswerDetail{QuestionID: id, Reason: ReasonUnknownQuestion})
	}
	if len(details) > 0 {
		return &AnswersError{Details: details}
	}
	return nil
}

// Normalize drops empty answers of optional questions so equal answers are stored the same way.
func (s *Survey) Normalize(answers Answers) Answers {
	out := make(Answers, len(answers))
	for id, picked := range answers {
		if pos, ok := s.idx.question[id]; ok && len(picked) == 0 && !s.Questions[pos].Required {
			continue
		}
		out[id] = slices.Clone(picked)
	}
	return out
}

func (s *Survey) visibility(answers Answers) []bool {
	visible := make([]bool, len(s.Questions))
	for i, q := range s.Questions {
		if q.ShowIf == nil {
			visible[i] = true
			continue
		}
		parent, ok := s.idx.question[q.ShowIf.QuestionID]
		if !ok || parent >= i || !visible[parent] {
			continue
		}
		visible[i] = slices.ContainsFunc(answers[s.Questions[parent].ID], func(opt string) bool {
			return s.hasOption(parent, opt) && slices.Contains(q.ShowIf.AnyOf, opt)
		})
	}
	return visible
}

func (s *Survey) problem(pos int, q Question, picked []string, visible bool) string {
	if !visible {
		if len(picked) > 0 {
			return ReasonHidden
		}
		return ""
	}
	if slices.ContainsFunc(picked, func(opt string) bool { return !s.hasOption(pos, opt) }) {
		return ReasonUnknownOption
	}
	if hasDuplicate(picked) {
		return ReasonDuplicate
	}
	if q.Type == TypeSingle && len(picked) > 1 {
		return ReasonTooMany
	}
	if q.Required && len(picked) == 0 {
		return ReasonRequired
	}
	return ""
}

func hasDuplicate(values []string) bool {
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		if seen[v] {
			return true
		}
		seen[v] = true
	}
	return false
}
