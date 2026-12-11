package domain

import (
	"errors"
	"strings"
	"time"
)

type AuthorizationContentLevel string

const (
	AuthorizationContentMetadata AuthorizationContentLevel = "metadata"
	AuthorizationContentSummary  AuthorizationContentLevel = "summary"
	AuthorizationContentSnippet  AuthorizationContentLevel = "snippet"
	AuthorizationContentFull     AuthorizationContentLevel = "full"
)

type AuthorizationPolicyVersion struct {
	PolicyType    string `json:"policy_type"`
	PolicyRef     string `json:"policy_ref"`
	PolicyVersion string `json:"policy_version"`
}

type AuthorizationUseDecision struct {
	Allowed    bool
	ReasonCode string
}

// AuthorizationContentLevelForKind maps News content kinds to the disclosure hierarchy.
func AuthorizationContentLevelForKind(kind ContentKind) (AuthorizationContentLevel, bool) {
	switch kind {
	case ContentMetadata, ContentTitle:
		return AuthorizationContentMetadata, true
	case ContentAbstract:
		return AuthorizationContentSummary, true
	case ContentSnippet:
		return AuthorizationContentSnippet, true
	case ContentFullText:
		return AuthorizationContentFull, true
	default:
		return "", false
	}
}

func validAuthorizationContentLevel(value AuthorizationContentLevel) bool {
	switch value {
	case AuthorizationContentMetadata, AuthorizationContentSummary, AuthorizationContentSnippet, AuthorizationContentFull:
		return true
	default:
		return false
	}
}

func canonicalOpaqueRef(value string) bool {
	return value != "" && value == strings.TrimSpace(value)
}

var ErrAuthorizationBindingInvalid = errors.New("news.authorization.binding_invalid")

// 保留当前策略判定的时间字段语义；策略版本必须来自 Observation。
var _ = time.Time{}
