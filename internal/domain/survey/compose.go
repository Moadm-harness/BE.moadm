package survey

// Composition is the result of composing fragments from answers.
type Composition struct {
	Tool          string
	SurveyVersion string
	Fragments     []ComposedFragment
	AppliedRules  []AppliedRule
	Warnings      []string
}

// ComposedFragment is a selected fragment with its mode and reasons.
type ComposedFragment struct {
	ID          string
	Category    string
	Name        string
	Description string
	Mode        string
	Reasons     []Reason
}

// Reason tells why a fragment is in the composition.
type Reason struct {
	QuestionID string
	OptionID   string
	RuleID     string
}

// AppliedRule is a rule that changed the fragment set.
type AppliedRule struct {
	ID          string
	Description string
}

// Compose validates answers and composes fragments by the catalog rules.
func (s *Survey) Compose(answers Answers) (Composition, error) {
	return Composition{}, nil
}
