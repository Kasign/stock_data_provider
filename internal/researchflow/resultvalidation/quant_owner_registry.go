package resultvalidation

import (
	"encoding/json"

	quantresult "example.com/stock-analysis-flow/internal/quant/result"
)

// NewQuantOwnerPayloadRegistry 用 Quant owner 的强类型解码器构造 Registry，
// 复现 Quant Envelope 已注册的 discriminator：indicator/1.0.0、factor/1.0.0、
// trend/1.0.0、risk/1.0.0、risk/2.0.0。
//
// indicator 与 factor 的 Envelope 注册分别由 QNT-CTR-004 容器与 DEC-058 的
// additive 修订授权；Researchflow 只委托 Quant 的 DecodePayload 做类型判定，
// 不复制 payload 解析规则。
func NewQuantOwnerPayloadRegistry() (*Registry, error) {
	items := []struct {
		resultType string
		version    string
	}{
		{resultType: "indicator", version: "1.0.0"},
		{resultType: "factor", version: "1.0.0"},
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
