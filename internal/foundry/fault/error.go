// Package fault defines errors shared by transport, operations, and frontends.
package fault

import (
	"context"
	"errors"
)

type Error struct {
	Exit      int    `json:"-"`
	Kind      string `json:"kind"`
	Message   string `json:"message"`
	Hint      string `json:"hint,omitempty"`
	Status    int    `json:"status,omitempty"`
	Code      string `json:"code,omitempty"`
	TraceID   string `json:"traceId,omitempty"`
	Category  string `json:"category,omitempty"`
	Retryable bool   `json:"retryable"`
}

func (e *Error) Error() string { return e.Message }

func New(code int, message string) *Error {
	kinds := map[int]string{1: "unexpected", 2: "usage", 3: "notFound", 4: "conflict", 5: "authentication", 6: "unsupported", 7: "timeout", 8: "remoteFailed", 130: "interrupted"}
	return &Error{Exit: code, Kind: kinds[code], Message: message}
}

func From(err error) *Error {
	if f, ok := errors.AsType[*Error](err); ok {
		return f
	}
	if errors.Is(err, context.Canceled) {
		return New(130, "interrupted")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return New(7, "polling timeout")
	}
	return New(1, err.Error())
}
