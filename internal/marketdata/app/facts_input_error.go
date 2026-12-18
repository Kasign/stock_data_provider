package app

import "errors"

// Facts source errors distinguish an unavailable source from a source that returned
// incomplete/inconsistent evidence. They are input gaps, not authorization or storage failures.
var (
	ErrOrderBookFactsSourceUnavailable = errors.New("order-book facts source unavailable")
	ErrOrderBookFactsSourceIncomplete  = errors.New("order-book facts source incomplete")
	ErrLimitPoolFactsSourceUnavailable = errors.New("limit-pool facts source unavailable")
	ErrLimitPoolFactsSourceIncomplete  = errors.New("limit-pool facts source incomplete")
)

type OrderBookFactsInputReason string

const (
	OrderBookFactsInputSourceUnavailable OrderBookFactsInputReason = "source_unavailable"
	OrderBookFactsInputSourceIncomplete  OrderBookFactsInputReason = "source_incomplete"
)

type OrderBookFactsInputError struct {
	Reason OrderBookFactsInputReason
	Detail string
}

func (e *OrderBookFactsInputError) Error() string {
	if e == nil {
		return "order-book facts input is unavailable"
	}
	if e.Detail == "" {
		return "order-book facts input is unavailable: " + string(e.Reason)
	}
	return "order-book facts input is unavailable: " + string(e.Reason) + ": " + e.Detail
}

func (e *OrderBookFactsInputError) Unwrap() error {
	if e == nil {
		return nil
	}
	switch e.Reason {
	case OrderBookFactsInputSourceUnavailable:
		return ErrOrderBookFactsSourceUnavailable
	case OrderBookFactsInputSourceIncomplete:
		return ErrOrderBookFactsSourceIncomplete
	default:
		return nil
	}
}

type LimitPoolFactsInputReason string

const (
	LimitPoolFactsInputSourceUnavailable LimitPoolFactsInputReason = "source_unavailable"
	LimitPoolFactsInputSourceIncomplete  LimitPoolFactsInputReason = "source_incomplete"
)

type LimitPoolFactsInputError struct {
	Reason LimitPoolFactsInputReason
	Detail string
}

func (e *LimitPoolFactsInputError) Error() string {
	if e == nil {
		return "limit-pool facts input is unavailable"
	}
	if e.Detail == "" {
		return "limit-pool facts input is unavailable: " + string(e.Reason)
	}
	return "limit-pool facts input is unavailable: " + string(e.Reason) + ": " + e.Detail
}

func (e *LimitPoolFactsInputError) Unwrap() error {
	if e == nil {
		return nil
	}
	switch e.Reason {
	case LimitPoolFactsInputSourceUnavailable:
		return ErrLimitPoolFactsSourceUnavailable
	case LimitPoolFactsInputSourceIncomplete:
		return ErrLimitPoolFactsSourceIncomplete
	default:
		return nil
	}
}
