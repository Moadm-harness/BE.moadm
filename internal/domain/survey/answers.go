package survey

import "errors"

var ErrInvalidAnswers = errors.New("invalid answers")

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
	return ""
}

// ValidateAnswers checks answers against the catalog.
func (s *Survey) ValidateAnswers(answers Answers) error {
	return nil
}
