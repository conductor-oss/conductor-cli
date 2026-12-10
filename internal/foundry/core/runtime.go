package core

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
)

type RuntimeApplied struct{ Accepted }

var environmentName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (s *Service) ConfigureRuntime(ctx context.Context, ref Selector, change foundry.RuntimeConfigurationChange, policy WaitPolicy) (Accepted, error) {
	if err := ValidateRuntimeConfiguration(change); err != nil {
		return Accepted{}, err
	}
	return s.mutate(ctx, ref, policy, func(ctx context.Context, id string) (foundry.Accepted, error) {
		return s.API.ConfigureDeployment(ctx, id, change)
	})
}

func ValidateRuntimeConfiguration(change foundry.RuntimeConfigurationChange) error {
	if change.Args == nil && change.Env == nil {
		return fault.New(2, "supply runtime arguments or environment variables")
	}
	var values []string
	if change.Args != nil {
		if *change.Args == nil || len(*change.Args) > 256 {
			return fault.New(2, "args must be an array of at most 256 strings")
		}
		values = append(values, (*change.Args)...)
	}
	if change.Env != nil {
		if err := validateRuntimeEnvironment(*change.Env); err != nil {
			return err
		}
		for key, value := range *change.Env {
			values = append(values, key, value)
		}
	}
	return validateRuntimeValues(values)
}

func validateRuntimeEnvironment(env map[string]string) error {
	if env == nil || len(env) > 256 {
		return fault.New(2, "env must be an object of at most 256 string values")
	}
	for key := range env {
		if !environmentName.MatchString(key) {
			return fault.New(2, "environment names must match [A-Za-z_][A-Za-z0-9_]*")
		}
		switch key {
		case "CONDUCTOR_SERVER_URL", "CONDUCTOR_AUTH_KEY", "CONDUCTOR_AUTH_SECRET":
			return fault.New(2, "Foundry-managed environment variables cannot be configured")
		}
	}
	return nil
}

func validateRuntimeValues(values []string) error {
	size := 0
	for _, value := range values {
		if !utf8.ValidString(value) || strings.ContainsRune(value, '\x00') {
			return fault.New(2, "runtime values must be valid UTF-8 without NUL characters")
		}
		size += len(value)
	}
	if size > 65536 {
		return fault.New(2, "runtime arguments and environment exceed 64 KiB combined")
	}
	return nil
}
