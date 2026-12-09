package corpus

import "testing"

func TestPerLanguageTargetKindNamesOnlyKindTakingLanguages(t *testing.T) {
	env := &environment{
		languages:           []string{"go", "ts", "proto"},
		targetKindLanguages: []string{"go", "ts"},
		targetKinds:         []string{"application", "library"},
	}
	doc := &Expectation{TargetKind: TargetKind{PerLanguage: map[string]string{"go": "application", "ts": "library"}}}
	if errs := checkVocabularies(doc, env); len(errs) != 0 {
		t.Errorf("checkVocabularies(go and ts kinds, proto row present) = %v, want none", errs)
	}
	doc.TargetKind.PerLanguage["proto"] = "library"
	if errs := checkVocabularies(doc, env); len(errs) != 1 {
		t.Errorf("checkVocabularies(a proto kind) = %v, want one refusal", errs)
	}
}
