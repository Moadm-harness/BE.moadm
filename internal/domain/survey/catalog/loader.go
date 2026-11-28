package catalog

import (
	_ "embed"
	"fmt"
	"sync"

	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
)

//go:embed survey.json
var surveyJSON []byte

var load = sync.OnceValues(func() (*survey.Survey, error) {
	s, err := survey.Parse(surveyJSON)
	if err != nil {
		return nil, fmt.Errorf("load embedded survey: %w", err)
	}
	if err := s.Check(); err != nil {
		return nil, fmt.Errorf("check embedded survey: %w", err)
	}
	return s, nil
})

// Load parses and checks the embedded survey.json once. Callers must not modify the result.
func Load() (*survey.Survey, error) {
	return load()
}
