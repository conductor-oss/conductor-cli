// Package render formats results without owning process streams or environment.
package render

import (
	"strings"
	"time"
)

type Options struct {
	JSON, CSV, NoHeaders    bool
	ASCII                   *bool
	Color, Format, Timezone string
}
type Mode struct {
	Options
	Out, Err         Display
	ASCII            bool
	WithoutResources bool
	ShowOrigin       bool
	Plain            bool
	Location         *time.Location
}

type Stream struct {
	Terminal bool
	Width    int
}

type Display struct {
	Color bool
	Width int
}

func Resolve(o Options, env map[string]string, out, err Stream) Mode {
	ascii := !unicodeLocale(env)
	if o.ASCII != nil {
		ascii = *o.ASCII
	}
	m := Mode{Options: o, ASCII: ascii,
		Out: Display{Color: !o.JSON && !o.CSV && colors(o.Color, env, out.Terminal), Width: out.Width},
		Err: Display{Color: !o.JSON && colors(o.Color, env, err.Terminal), Width: err.Width},
	}
	m.Location = m.location()
	return m
}

func (m Mode) stderr() Mode {
	m.Out = m.Err
	return m
}

func (m Mode) location() *time.Location {
	if m.Location != nil {
		return m.Location
	}
	if m.Timezone == "utc" {
		return time.UTC
	}
	return time.Local
}

func unicodeLocale(env map[string]string) bool {
	if PlainTerminal(env["TERM"]) {
		return false
	}
	for _, k := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if v := env[k]; v != "" {
			return strings.Contains(strings.ReplaceAll(strings.ToUpper(v), "-", ""), "UTF8")
		}
	}
	return false
}

// PlainTerminal reports whether TERM lacks ANSI control support.
func PlainTerminal(term string) bool {
	return term == "dumb" || term == "unknown"
}

func colors(mode string, env map[string]string, tty bool) bool {
	switch mode {
	case "never":
		return false
	case "always":
		return true
	}
	if env["NO_COLOR"] != "" {
		return false
	}
	if v := env["CLICOLOR_FORCE"]; v != "" && v != "0" {
		return true
	}
	return tty && env["CLICOLOR"] != "0" && !PlainTerminal(env["TERM"]) && env["TERM"] != "vt100"
}
