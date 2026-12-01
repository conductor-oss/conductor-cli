package cli

import (
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/spf13/pflag"
)

// resolveDuration leaves explicit flags in place; all environment durations use Go syntax.
func resolveDuration(flagChanged bool, env map[string]string, name string, value *time.Duration) error {
	if flagChanged {
		return nil
	}
	raw, ok := env[name]
	if !ok {
		return nil
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil {
		return fault.New(2, name+" must be a Go duration with a unit (for example, 30s or 2m)")
	}
	*value = parsed
	return nil
}

func (a *app) resolveTimeouts(flags *pflag.FlagSet) error {
	for _, setting := range []struct {
		flag, env string
		value     *time.Duration
	}{
		{"request-timeout", "FOUNDRY_REQUEST_TIMEOUT", &a.timeouts.Request},
		{"connect-timeout", "FOUNDRY_CONNECT_TIMEOUT", &a.timeouts.Connect},
		{"upload-idle-timeout", "FOUNDRY_UPLOAD_IDLE_TIMEOUT", &a.timeouts.UploadIdle},
	} {
		if err := resolveDuration(flags.Changed(setting.flag), a.env, setting.env, setting.value); err != nil {
			return err
		}
		if *setting.value <= 0 {
			return fault.New(2, "--"+setting.flag+" must be greater than zero")
		}
	}
	return nil
}
