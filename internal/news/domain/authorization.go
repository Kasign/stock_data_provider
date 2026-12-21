package domain

import (
	"strings"
	"unicode"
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

func canonicalOpaqueRef(value string) bool {
	return value != "" && len(value) <= 256 && value == strings.TrimSpace(value) && strings.IndexFunc(value, unicode.IsControl) < 0
}

func authorizationContentRank(level AuthorizationContentLevel) int {
	switch level {
	case AuthorizationContentMetadata:
		return 1
	case AuthorizationContentSummary:
		return 2
	case AuthorizationContentSnippet:
		return 3
	case AuthorizationContentFull:
		return 4
	default:
		return 0
	}
}
