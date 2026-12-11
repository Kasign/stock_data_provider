package evidence

// PurposeCode is the purpose used when Research asks a source module to
// re-check current access to an Evidence record.
type PurposeCode string

const (
	PurposeQuantAnalysis    PurposeCode = "quant_analysis"
	PurposeResearchAnalysis PurposeCode = "research_analysis"
	PurposeRiskReview       PurposeCode = "risk_review"
	PurposeUserDisplay      PurposeCode = "user_display"
)
