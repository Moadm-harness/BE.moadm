package survey

import "fmt"

// ResolvedFragment is a saved fragment read through the current catalog.
type ResolvedFragment struct {
	FragmentView
	Instruction string
}

// Resolution is the current view of a saved kit's fragments.
type Resolution struct {
	Fragments []ResolvedFragment
	Warnings  []string
}

// Resolve reads saved fragment IDs through the current catalog without running the rules again.
// Fragments that left the catalog or lost their vetting are dropped with a warning.
func (s *Survey) Resolve(tool, surveyVersion string, fragmentIDs []string) Resolution {
	res := Resolution{Fragments: []ResolvedFragment{}, Warnings: []string{}}
	// Why: warnings must read missing → unvetted → version, so each kind is collected apart.
	var missing, unvetted []string
	for _, id := range fragmentIDs {
		f, ok := s.fragment(id)
		switch {
		case !ok:
			missing = append(missing, "현재 설문에 없는 조각을 뺐습니다: "+id)
		case f.External && !f.Vetted:
			unvetted = append(unvetted, "검수가 끝나지 않은 조각을 뺐습니다: "+id)
		default:
			res.Fragments = append(res.Fragments, ResolvedFragment{FragmentView: viewOf(f, tool), Instruction: f.Instruction})
		}
	}
	res.Warnings = append(append(res.Warnings, missing...), unvetted...)
	if surveyVersion != s.Version {
		res.Warnings = append(res.Warnings, fmt.Sprintf("이 Kit은 설문 버전 %s로 만들었습니다. 현재 설문 버전은 %s입니다.", surveyVersion, s.Version))
	}
	return res
}
