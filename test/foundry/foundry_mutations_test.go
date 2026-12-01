//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

type contractCommandError struct {
	cause   error
	Failure struct {
		Code   string `json:"code"`
		Status int    `json:"status"`
	} `json:"error"`
}

func (e *contractCommandError) Error() string { return e.cause.Error() }
func (e *contractCommandError) Unwrap() error { return e.cause }

func (c *contractCLI) runMutation(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	for {
		out, err := c.run(args...)
		var failure *contractCommandError
		if !errors.As(err, &failure) || failure.Failure.Status != http.StatusBadRequest || failure.Failure.Code != "JOB_IN_PROGRESS" {
			return out, err
		}
		if pauseErr := foundry.Pause(ctx, time.Second); pauseErr != nil {
			return out, err
		}
	}
}

func (c *contractCLI) mustRunMutation(result any, args ...string) {
	c.t.Helper()
	out, err := c.runMutation(args...)
	if err != nil {
		c.t.Fatal(err)
	}
	if result != nil {
		if err := json.Unmarshal(out, result); err != nil {
			c.t.Fatal(err)
		}
	}
}
