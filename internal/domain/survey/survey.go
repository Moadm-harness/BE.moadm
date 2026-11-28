package survey

// Survey is the survey catalog: questions, fragments, and composition rules.
type Survey struct {
	Version        string     `json:"version"`
	ToolQuestionID string     `json:"toolQuestionId"`
	Fragments      []Fragment `json:"fragments"`
	Questions      []Question `json:"questions"`
	Rules          []Rule     `json:"rules"`
}

// Fragment is one unit of an AI Kit.
type Fragment struct {
	ID               string   `json:"id"`
	Category         string   `json:"category"`
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	Instruction      string   `json:"instruction"`
	RequiresKey      bool     `json:"requiresKey"`
	External         bool     `json:"external"`
	Vetted           bool     `json:"vetted"`
	UnsupportedTools []string `json:"unsupportedTools"`
}

// Question is one survey question.
type Question struct {
	ID       string   `json:"id"`
	Category string   `json:"category"`
	Text     string   `json:"text"`
	Type     string   `json:"type"`
	Required bool     `json:"required"`
	ShowIf   *ShowIf  `json:"showIf,omitempty"`
	Options  []Option `json:"options"`
}

// ShowIf shows a question only when a previous answer matches.
type ShowIf struct {
	QuestionID string   `json:"questionId"`
	AnyOf      []string `json:"anyOf"`
}

// Option is one answer choice and the fragments it selects.
type Option struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Fragments []string `json:"fragments"`
}

// Rule is a composition rule of type replace, imply, or exclusive.
type Rule struct {
	ID             string   `json:"id"`
	Type           string   `json:"type"`
	Description    string   `json:"description"`
	When           []string `json:"when,omitempty"`
	From           string   `json:"from,omitempty"`
	To             string   `json:"to,omitempty"`
	HasFragment    []string `json:"hasFragment,omitempty"`
	AnyRequiresKey bool     `json:"anyRequiresKey,omitempty"`
	Add            string   `json:"add,omitempty"`
	Group          []string `json:"group,omitempty"`
}

// Parse decodes survey JSON and rejects unknown fields.
func Parse(data []byte) (*Survey, error) {
	return nil, nil
}

// Check validates the integrity of the catalog data.
func (s *Survey) Check() error {
	return nil
}
