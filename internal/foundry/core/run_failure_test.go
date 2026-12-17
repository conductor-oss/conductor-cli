package core

import (
	"testing"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

func TestRunFailurePreservesRetryMetadata(t *testing.T) {
	for _, retryable := range []bool{false, true} {
		run := foundry.Run{State: "FAILED", Error: &foundry.APIError{
			Code: "FUTURE_CODE", Category: "FUTURE_CATEGORY", Message: "Guidance", CorrelationID: "support-id", Retryable: retryable,
		}}
		err := fault.From(runFailure(run, "run-id"))
		if err.Retryable != retryable || err.Category != run.Error.Category || err.Code != run.Error.Code || err.TraceID != "support-id" {
			t.Fatalf("lost error metadata: %+v", err)
		}
	}
}
