package resultvalidation

import (
	"encoding/json"

	quantresult "example.com/stock-analysis-flow/internal/quant/result"
)

// NewQuantOwnerPayloadRegistry 用 Quant owner 的强类型解码器构造 Registry，
// 复现 FLOW/QNT 冻结的三项 discriminator：trend/1.0.0、risk/1.0.0、risk/2.0.0。
//
// 这是 46846315a 注入契约改造的兼容构造：生产与测试仍需要一份默认 registry，
// 但类型判定继续委托给 Quant owner，Researchflow 不复制 payload 解析规则。
func NewQuantOwnerPayloadRegistry() (*Registry, error) {
	items := []struct {
		resultType string
		version    string
	}{
		{resultType: "trend", version: "1.0.0"},
		{resultType: "risk", version: "1.0.0"},
		{resultType: "risk", version: "2.0.0"},
	}
	registrations := make([]PayloadValidatorRegistration, 0, len(items))
	for _, item := range items {
		resultType, version := item.resultType, item.version
		registrations = append(registrations, PayloadValidatorRegistration{
			ResultType:           resultType,
			PayloadSchemaVersion: version,
			Validator: PayloadValidatorFunc(func(payload json.RawMessage) error {
				_, err := quantresult.DecodePayload(resultType, version, payload)
				return err
			}),
		})
	}
	return NewQuantPayloadRegistry(DefaultQuantEnvelopeSchemaVersion, registrations...)
}
