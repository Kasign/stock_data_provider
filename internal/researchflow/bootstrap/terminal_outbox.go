package bootstrap

// TerminalOutboxPayload is the validated Researchflow event payload delivered to Server adapters.
type TerminalOutboxPayload struct {
	SourceEventRef    string  `json:"source_event_ref"`
	RunRef            string  `json:"run_ref"`
	Status            string  `json:"status"`
	TerminationReason *string `json:"termination_reason"`
	SystemAsOf        string  `json:"system_as_of"`
	FinishedAt        string  `json:"finished_at"`
	ResultSummaryRef  *string `json:"result_summary_ref"`
	TemplateRef       string  `json:"template_ref"`
	TemplateVersion   string  `json:"template_version"`
}
