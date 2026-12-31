package domain

type TemplateFormat string

const (
	TemplateFormatText     TemplateFormat = "text"
	TemplateFormatHTML     TemplateFormat = "html"
	TemplateFormatMarkdown TemplateFormat = "markdown"
)

// RenderedContent 是用当前模板定义渲染出的投递内容。
type RenderedContent struct {
	TemplateID              string
	TemplateDigest          string
	EventPayloadFingerprint string
	Format                  TemplateFormat
	Subject                 string
	Body                    string
}
