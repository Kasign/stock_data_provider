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
	// Text 保留用户原始输入，作为解释器的唯一自然语言来源；不在此结构中缓存模型推断结果。
	Text string
}

// ValidateQuestion 只校验用户原始输入边界，不猜测证券、时间或问题类型。
// ValidateQuestion 只校验原始文本是否可处理，不在入口层猜测证券、时间或问题类型。
// 字符数按 Unicode 字符而非 UTF-8 字节计算，避免中文问题被错误地按字节数限长。
func ValidateQuestion(question Question) error {
	if strings.TrimSpace(question.Text) == "" {
		return errors.New("问股问题不能为空")
	}
	if utf8.RuneCountInString(question.Text) > maxQuestionLength {
		return errors.New("问股问题不能超过 4000 个字符")
	}
	return nil
}
