package resultvalidation

import (
	"encoding/json"

	quantresult "example.com/stock-analysis-flow/internal/quant/result"
)

// NewQuantOwnerPayloadRegistry 用 Quant owner 的强类型解码器构造当前 Payload Registry。
//
// indicator 与 factor 的 Envelope 注册分别由 QNT-CTR-004 容器与 DEC-058 的
// additive 修订授权；Researchflow 只委托 Quant 的 DecodePayload 做类型判定，
// 不复制 payload 解析规则。
func NewQuantOwnerPayloadRegistry() (*Registry, error) {
	items := []string{"indicator", "factor", "trend", "risk"}
	registrations := make([]PayloadValidatorRegistration, 0, len(items))
	for _, item := range items {
		resultType := item
		registrations = append(registrations, PayloadValidatorRegistration{
			ResultType:           resultType,
			Validator: PayloadValidatorFunc(func(payload json.RawMessage) error {
				_, err := quantresult.DecodePayload(resultType, payload)
				return err
			}),
		})
	}
	return NewQuantPayloadRegistry(registrations...)
}
