package render

import (
	"fmt"
	"io"

	"github.com/conductor-oss/conductor-cli/internal/foundry/auth"
)

// plainOutput keeps login results and diagnostics readable without table fields.
// Structured formats are handled by Result before reaching this function.
func plainOutput(w io.Writer, value any, m Mode) error {
	switch v := value.(type) {
	case auth.Identity:
		_, err := fmt.Fprintf(w, "Logged in to %s\n", Safe(v.Issuer, m.ASCII))
		return err
	case errorResult:
		if _, err := fmt.Fprintf(w, "Error: %s\n", Safe(v.Error.Message, m.ASCII)); err != nil {
			return err
		}
		if v.Error.Hint != "" {
			_, err := fmt.Fprintln(w, Safe(v.Error.Hint, m.ASCII))
			return err
		}
		return nil
	case warningResult:
		_, err := fmt.Fprintf(w, "Warning: %s\n", Safe(v.Warning, m.ASCII))
		return err
	default:
		return fmt.Errorf("no plain output for %T", value)
	}
}
