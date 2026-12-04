package csl

type bibSubState struct {
	substitute   string
	rule         string
	prevRendered string
	prevShown    []string
}

func (e *engine) subsequentAuthorRule() string {
	if e.style == nil || e.style.bibliography == nil {
		return "complete-all"
	}
	if v := e.style.bibliography.attr("subsequent-author-substitute-rule"); v != "" {
		return v
	}
	return "complete-all"
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
