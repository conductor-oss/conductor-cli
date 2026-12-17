package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
)

type Setting struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Origin string `json:"origin,omitempty"`
}

var settingValues = map[string][]string{
	"display.color":    {"auto", "always", "never"},
	"display.ascii":    nil,
	"display.timezone": {"local", "utc"},
}

func ValidateSetting(key string, value *string) error {
	allowed, ok := settingValues[key]
	if !ok {
		return fault.New(2, "unknown CLI setting: "+key)
	}
	if value == nil {
		return nil
	}
	if key == "display.ascii" {
		if _, err := strconv.ParseBool(*value); err != nil {
			return fault.New(2, "display.ascii must be a boolean")
		}
		return nil
	}
	if !slices.Contains(allowed, *value) {
		return fault.New(2, "invalid value for "+key)
	}
	return nil
}

func (d Directories) WritePath(explicit string) (string, error) {
	paths, err := d.Paths(explicit)
	if err != nil {
		return "", err
	}
	return filepath.Abs(paths[len(paths)-1])
}

func Settings(paths []string) ([]Setting, error) {
	result := []Setting{
		{Key: "display.ascii", Origin: "default"},
		{Key: "display.color", Value: "auto", Origin: "default"},
		{Key: "display.timezone", Value: "local", Origin: "default"},
	}
	for _, path := range paths {
		data, err := os.ReadFile(path) //nolint:gosec // Local configuration paths are selected by the user.
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		file, err := Parse(path, data)
		if err != nil {
			return nil, err
		}
		values := displayValues(file.Display)
		for i := range result {
			if value := values[result[i].Key]; value != "" {
				result[i].Value, result[i].Origin = value, path
			}
		}
	}
	return result, nil
}

func displayValues(display Display) map[string]string {
	values := map[string]string{"display.color": display.Color, "display.timezone": display.Timezone}
	if display.ASCII != nil {
		values["display.ascii"] = strconv.FormatBool(*display.ASCII)
	}
	return values
}

func settingLiteral(key, value string) string {
	if key == "display.ascii" {
		boolean, _ := strconv.ParseBool(value) // Validated before encoding.
		return strconv.FormatBool(boolean)
	}
	return strconv.Quote(value)
}
