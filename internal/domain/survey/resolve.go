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
func (s *Survey) Resolve(tool, surveyVersion string, fragmentIDs []string) Resolution {
	res := Resolution{Fragments: []ResolvedFragment{}, Warnings: []string{}}
	for _, id := range fragmentIDs {
		f, ok := s.fragment(id)
		if !ok {
			res.Warnings = append(res.Warnings, "현재 설문에 없는 조각을 뺐습니다: "+id)
			continue
		}
		res.Fragments = append(res.Fragments, ResolvedFragment{FragmentView: viewOf(f, tool), Instruction: f.Instruction})
	}
	if surveyVersion != s.Version {
		res.Warnings = append(res.Warnings, fmt.Sprintf("이 Kit은 설문 버전 %s로 만들었습니다. 현재 설문 버전은 %s입니다.", surveyVersion, s.Version))
	}
	return res
}
