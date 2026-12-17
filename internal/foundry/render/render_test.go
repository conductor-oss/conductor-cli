package render

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/conductor-oss/conductor-cli/internal/foundry/core"
	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
	"github.com/conductor-oss/conductor-cli/internal/foundry/foundry"
	"github.com/conductor-oss/conductor-cli/internal/foundry/testutil"
)

func TestColorPolicy(t *testing.T) {
	cases := []struct {
		name, color string
		env         map[string]string
		tty, want   bool
	}{
		{"tty", "auto", nil, true, true}, {"pipe", "auto", nil, false, false},
		{"no-color", "auto", map[string]string{"NO_COLOR": "1", "CLICOLOR_FORCE": "1"}, true, false},
		{"explicit", "always", map[string]string{"NO_COLOR": "1"}, false, true},
		{"never", "never", nil, true, false}, {"dumb", "auto", map[string]string{"TERM": "dumb"}, true, false},
		{"unknown", "auto", map[string]string{"TERM": "unknown"}, true, false},
		{"vt100", "auto", map[string]string{"TERM": "vt100"}, true, false},
		{"kitty", "auto", map[string]string{"TERM": "xterm-kitty"}, true, true},
		{"xterm", "auto", map[string]string{"TERM": "xterm-256color"}, true, true},
		{"screen", "auto", map[string]string{"TERM": "screen-256color"}, true, true},
		{"tmux", "auto", map[string]string{"TERM": "tmux-256color"}, true, true},
		{"dumb forced", "auto", map[string]string{"TERM": "dumb", "CLICOLOR_FORCE": "1"}, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := colors(c.color, c.env, c.tty); got != c.want {
				t.Fatalf("color=%v", got)
			}
		})
	}
}

func TestColorAndASCII(t *testing.T) {
	ascii := true
	m := Resolve(Options{ASCII: &ascii}, map[string]string{"LANG": "C.UTF-8"}, Stream{Terminal: true, Width: 80}, Stream{Terminal: false, Width: 80})
	if !m.ASCII || !m.Out.Color || m.Err.Color {
		t.Fatalf("independent streams/ASCII: %+v", m)
	}
	m = Resolve(Options{JSON: true, Color: "always"}, nil, Stream{Terminal: true, Width: 80}, Stream{Terminal: true, Width: 80})
	if m.Out.Color || m.Err.Color {
		t.Fatal("JSON color")
	}
	m = Resolve(Options{}, map[string]string{"TERM": "unknown", "LANG": "C.UTF-8"}, Stream{Terminal: true, Width: 80}, Stream{Terminal: true, Width: 80})
	if !m.ASCII || m.Out.Color || m.Err.Color {
		t.Fatalf("unknown terminal: %+v", m)
	}
	m = Resolve(Options{}, map[string]string{"TERM": "xterm-kitty", "LANG": "C.UTF-8"}, Stream{Terminal: true, Width: 80}, Stream{Terminal: true, Width: 80})
	if m.ASCII || !m.Out.Color || !m.Err.Color {
		t.Fatalf("kitty terminal: %+v", m)
	}
}
func TestJSONAndSafeText(t *testing.T) {
	value := "accent \u00e9 pictograph \U0001f600 newline\n\x1b[31m"
	var b bytes.Buffer
	if err := JSON(&b, value); err != nil {
		t.Fatal(err)
	}
	for _, r := range b.String() {
		if r > 127 {
			t.Fatal("non-ASCII JSON")
		}
	}
	var decoded string
	if err := json.Unmarshal(b.Bytes(), &decoded); err != nil || decoded != value {
		t.Fatal("lossy JSON")
	}
	safe := Safe(value, false)
	if strings.ContainsAny(safe, "\x1b\n") || strings.ContainsRune(safe, 0x1f600) {
		t.Fatalf("unsafe text: %q", safe)
	}
}

func TestSafeText(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
		ascii             bool
	}{
		{"whitespace", "first\r\nsecond\tthird", "first second third", false},
		{"controls", "a\x00\x07\x1b\x7f\u009bb", "a?????b", false},
		{"formatting", "a\u202eb\u200bc", "a?b?c", false},
		{"unicode", "caf\u00e9 \u65e5\u672c", "caf\u00e9 \u65e5\u672c", false},
		{"ascii", "caf\u00e9 \u65e5\u672c", "caf? ??", true},
		{"pictographs", "a\U0001f600b", "a?b", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Safe(tc.input, tc.ascii); got != tc.want {
				t.Fatalf("Safe() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMultilineError(t *testing.T) {
	f := fault.New(2, "unknown command \"sso\" for \"foundry\"\r\n\r\nDid you mean this?\r\n\tstop\r\n")
	f.Hint = "First step\n\tsecond step\x1b"
	f.Code = "INVALID\nINPUT"
	f.TraceID = "trace\t123"
	for _, ascii := range []bool{false, true} {
		var out bytes.Buffer
		if err := Error(&out, f, Mode{ASCII: ascii}); err != nil {
			t.Fatal(err)
		}
		assertOutput(t, out.String(), []string{"ERROR", "CODE", "TRACE ID", "HINT", "unknown command", "Did you mean this?", "stop", "First step", "second step?"}, []string{"error:", "  code:", "  trace id:", "\x1b", "\r", "\t"})
		_ = testutil.TableText(t, out.String())
	}
	var out bytes.Buffer
	if err := Error(&out, f, Mode{Options: Options{JSON: true}}); err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Error fault.Error `json:"error"`
	}
	want := *f
	want.Exit = 0
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil || decoded.Error != want {
		t.Fatalf("JSON error changed: %s (%v)", out.String(), err)
	}
}
func TestCollectionFormats(t *testing.T) {
	items := []core.Sandbox{{Identifier: "a,b", ID: "id", Workspace: "workspace", Kind: "WORKER"}}
	var b bytes.Buffer
	if err := Result(&b, items, Mode{Options: Options{CSV: true}}); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(b.String())).ReadAll()
	if err != nil || len(rows) != 2 || rows[1][0] != "a,b" || !strings.Contains(b.String(), "\r\n") {
		t.Fatalf("CSV: %q", b.String())
	}
	b.Reset()
	if err := Result(&b, items, Mode{Options: Options{NoHeaders: true}}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(testutil.TableText(t, b.String()), "a,b\tid\t") {
		t.Fatalf("table: %q", b.String())
	}
	b.Reset()
	if err := Result(&b, []core.Sandbox{}, Mode{}); err != nil || !strings.HasPrefix(testutil.TableText(t, b.String()), "IDENTIFIER\tID\tDEPLOYMENT STATUS") {
		t.Fatal("empty human collection")
	}
	b.Reset()
	if err := Result(&b, []core.Sandbox{}, Mode{Options: Options{JSON: true}}); err != nil || strings.TrimSpace(b.String()) != "[]" {
		t.Fatal("empty JSON collection")
	}
}

func TestTimestampOutput(t *testing.T) {
	zone := time.FixedZone("PDT", -7*60*60)
	created := time.Date(2026, 10, 1, 14, 0, 0, 987654321, time.FixedZone("CEST", 2*60*60))
	item := core.Sandbox{Identifier: "demo", Workspace: "workspace", CreatedAt: created, LatestRun: &foundry.RunSummary{RunID: "run-123", CreatedAt: created}}
	var out bytes.Buffer
	if err := Result(&out, item, Mode{Location: zone}); err != nil {
		t.Fatal(err)
	}
	assertOutput(t, testutil.TableText(t, out.String()), []string{"RUN ID\tWORKSPACE", "run-123\tworkspace", "2026-10-01T05:00:01-07:00"}, []string{".987"})
	out.Reset()
	if err := Result(&out, item, Mode{Options: Options{Timezone: "utc"}, Location: time.UTC}); err != nil {
		t.Fatal(err)
	}
	assertOutput(t, out.String(), []string{"2026-10-01T12:00:01Z"}, nil)
	out.Reset()
	if err := Result(&out, item, Mode{Options: Options{JSON: true, Timezone: "utc"}}); err != nil {
		t.Fatal(err)
	}
	assertOutput(t, out.String(), []string{`"workspace": "workspace"`, `"runId": "run-123"`, "2026-10-01T14:00:01+02:00"}, []string{`"target"`, ".987"})
	out.Reset()
	if err := Result(&out, item, Mode{Options: Options{CSV: true, Timezone: "utc"}}); err != nil {
		t.Fatal(err)
	}
	assertOutput(t, out.String(), []string{"2026-10-01T14:00:01+02:00"}, []string{".987"})
	out.Reset()
	if err := Result(&out, item, Mode{Options: Options{Format: "{{.createdAt}}", Timezone: "utc"}}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "2026-10-01T14:00:01+02:00\n" {
		t.Fatalf("template: %s", out.String())
	}
	if !item.CreatedAt.Equal(created) || item.CreatedAt.Nanosecond() != created.Nanosecond() {
		t.Fatal("rendering changed the input")
	}
}

func TestTimestampRounding(t *testing.T) {
	for _, tc := range []struct {
		stamp string
		want  string
	}{
		{"2026-10-01T12:00:00Z", "2026-10-01T12:00:00Z"},
		{"2026-10-01T12:00:00.499999999Z", "2026-10-01T12:00:00Z"},
		{"2026-10-01T12:00:00.5Z", "2026-10-01T12:00:01Z"},
		{"2026-12-31T23:59:59.999999999Z", "2027-01-01T00:00:00Z"},
	} {
		t.Run(tc.stamp, func(t *testing.T) {
			stamp, err := time.Parse(time.RFC3339Nano, tc.stamp)
			if err != nil {
				t.Fatal(err)
			}
			items := []core.Sandbox{{CreatedAt: stamp}}
			for _, options := range []Options{{}, {JSON: true}, {CSV: true}, {Format: "{{.createdAt}}"}} {
				var out bytes.Buffer
				if err := Result(&out, items, Mode{Options: options, Location: time.UTC}); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(out.String(), tc.want) {
					t.Fatalf("options %+v: got %q, want %q", options, out.String(), tc.want)
				}
			}
			if items[0].CreatedAt != stamp {
				t.Fatal("rendering changed the input")
			}
		})
	}
}

func assertOutput(t *testing.T, got string, want, reject []string) {
	t.Helper()
	for _, fragment := range want {
		if !strings.Contains(got, fragment) {
			t.Fatalf("missing %q in %s", fragment, got)
		}
	}
	for _, fragment := range reject {
		if strings.Contains(got, fragment) {
			t.Fatalf("unexpected %q in %s", fragment, got)
		}
	}
}

func TestASCIIRenderingOverride(t *testing.T) {
	enabled, disabled := true, false
	for _, tc := range []struct {
		name     string
		override *bool
		env      map[string]string
		ascii    bool
	}{
		{"automatic unicode", nil, map[string]string{"LANG": "C.UTF-8"}, false},
		{"automatic ascii", nil, map[string]string{"LANG": "C"}, true},
		{"force ascii", &enabled, map[string]string{"LANG": "C.UTF-8"}, true},
		{"allow unicode", &disabled, map[string]string{"LANG": "C", "TERM": "dumb"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode := Resolve(Options{ASCII: tc.override}, tc.env, Stream{Terminal: true, Width: 80}, Stream{Terminal: true, Width: 80})
			var out bytes.Buffer
			if err := Result(&out, map[string]string{"name": "café"}, mode); err != nil {
				t.Fatal(err)
			}
			if mode.ASCII != tc.ascii || strings.Contains(out.String(), "┌") == tc.ascii || strings.Contains(out.String(), "café") == tc.ascii {
				t.Fatalf("ASCII=%t, output=%q", mode.ASCII, out.String())
			}
		})
	}
}
