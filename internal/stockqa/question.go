package stockqa

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	maxQuestionLength      = 4000
	maxSecurityQueryLength = 64
	maxTimeExpressionLength = 64
)

// Question 是用户本轮输入的最小内部表示；证券和时间表达保留原文供确定性解析。
type Question struct {
	Text            string
	SecurityQuery   string
	TimeExpression  string
}

// ValidateQuestion 校验输入边界，不尝试用模型猜测证券或补全含糊时间。
func ValidateQuestion(question Question) error {
	if strings.TrimSpace(question.Text) == "" {
		return errors.New("问股问题不能为空")
	}
	if utf8.RuneCountInString(question.Text) > maxQuestionLength {
		return errors.New("问股问题不能超过 4000 个字符")
	}
	if utf8.RuneCountInString(question.SecurityQuery) > maxSecurityQueryLength {
		return errors.New("证券查询内容不能超过 64 个字符")
	}
	if utf8.RuneCountInString(question.TimeExpression) > maxTimeExpressionLength {
		return errors.New("时间表达不能超过 64 个字符")
	}
	return nil
}
