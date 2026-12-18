package stockqa

import (
	"strings"
	"testing"
)

func TestValidateQuestionAcceptsMinimalInput(t *testing.T) {
	if err := ValidateQuestion(Question{Text: "贵州茅台最近表现如何？"}); err != nil {
		t.Fatalf("ValidateQuestion() error = %v", err)
	}
}

func TestValidateQuestionRejectsEmptyAndOversizedInput(t *testing.T) {
	for _, tc := range []struct {
		name     string
		question Question
	}{
		{"empty", Question{Text: "  "}},
		{"question too long", Question{Text: strings.Repeat("问", 4001)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateQuestion(tc.question); err == nil {
				t.Fatal("invalid question unexpectedly accepted")
			}
		})
	}
}
