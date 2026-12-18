package stockqa

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	maxQuestionLength       = 4000
	maxTimeExpressionLength = 64
)

// Question 只保存用户原始问题；结构化意图必须由 QuestionInterpreter 提取，不能由调用方伪造。
type Question struct {
	Text string
}

// ValidateQuestion 只校验用户原始输入边界，不猜测证券、时间或问题类型。
func ValidateQuestion(question Question) error {
	if strings.TrimSpace(question.Text) == "" {
		return errors.New("问股问题不能为空")
	}
	if utf8.RuneCountInString(question.Text) > maxQuestionLength {
		return errors.New("问股问题不能超过 4000 个字符")
	}
	return nil
}
