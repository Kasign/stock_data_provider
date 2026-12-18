package stockqa

import (
	"strings"
	"testing"
)

func TestValidateQuestionAcceptsMinimalInput(t *testing.T) {
	if err := ValidateQuestion(Question{Text: "贵州茅台最近表现如何？", SecurityQuery: "贵州茅台", TimeExpression: "近20天"}); err != nil {
		t.Fatalf("ValidateQuestion() error = %v", err)
	}
}

func TestValidateQuestionRejectsEmptyAndOversizedInput(t *testing.T) {
	cases := []struct {
		name string
		question Question
	}{
		{"empty", Question{Text: "  "}},
		{"question too long", Question{Text: strings.Repeat("问", 4001)}},
		{"security query too long", Question{Text: "查询", SecurityQuery: strings.Repeat("股", 65)}},
		{"time expression too long", Question{Text: "查询", TimeExpression: strings.Repeat("日", 65)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateQuestion(tc.question); err == nil {
				t.Fatal("invalid question unexpectedly accepted")
			}
		})
	}
}
