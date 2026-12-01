package logging

import (
	"context"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// ComponentKey names the attribute that the handler shows as a message prefix.
const ComponentKey = "component"

// Options configure a Handler.
type Options struct {
	Level slog.Leveler
	// Terminal selects a short time of day instead of a full timestamp.
	Terminal bool
	// Color highlights levels and attribute keys with ANSI escapes.
	Color bool
}

// New returns a logger writing to w, or a discarding logger when the level is off.
func New(w io.Writer, opts Options) *slog.Logger {
	if opts.Level == nil {
		opts.Level = slog.LevelInfo
	}
	if opts.Level.Level() == LevelOff {
		return discard
	}
	return slog.New(&Handler{opts: opts, mu: &sync.Mutex{}, w: w})
}

// Handler formats records as one line each:
//
//	2026-10-07T12:00:00-05:00 [DEBUG] http: response status=200 duration=142ms
//
// String values are quoted when they contain spaces, quotes, or control
// characters, so server-supplied text cannot inject terminal escapes.
type Handler struct {
	opts      Options
	mu        *sync.Mutex
	w         io.Writer
	component string
	group     string // prefix for attribute keys, ending in "."
	attrs     []byte // preformatted attributes from WithAttrs
}

func (h *Handler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.opts.Level.Level()
}

func (h *Handler) Handle(_ context.Context, r slog.Record) error {
	buf := make([]byte, 0, 256)
	if !r.Time.IsZero() {
		layout := time.RFC3339
		if h.opts.Terminal {
			layout = time.TimeOnly
		}
		buf = r.Time.Round(time.Second).AppendFormat(buf, layout)
		buf = append(buf, ' ')
	}
	buf = h.appendLevel(buf, r.Level)
	if h.component != "" {
		buf = append(buf, escape(h.component)...)
		buf = append(buf, ": "...)
	}
	buf = append(buf, escape(r.Message)...)
	buf = append(buf, h.attrs...)
	r.Attrs(func(a slog.Attr) bool {
		buf = h.appendAttr(buf, h.group, a)
		return true
	})
	buf = append(buf, '\n')
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := h.w.Write(buf)
	return err
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := *h
	next.attrs = append([]byte(nil), h.attrs...)
	for _, a := range attrs {
		if a.Key == ComponentKey && h.group == "" {
			next.component = a.Value.Resolve().String()
			continue
		}
		next.attrs = h.appendAttr(next.attrs, h.group, a)
	}
	return &next
}

func (h *Handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	next := *h
	next.group += name + "."
	return &next
}

var levelColors = map[slog.Level]string{LevelTrace: "2", slog.LevelDebug: "2", slog.LevelInfo: "36", slog.LevelWarn: "33", slog.LevelError: "31"}

func (h *Handler) appendLevel(buf []byte, level slog.Level) []byte {
	name := level.String()
	if level == LevelTrace {
		name = "TRACE"
	}
	label := "[" + name + "]"
	if color, ok := levelColors[level]; ok && h.opts.Color {
		label = "\x1b[" + color + "m" + label + "\x1b[0m"
	}
	buf = append(buf, label...)
	// Pad the four-letter levels so messages align.
	if len(name) == 4 {
		buf = append(buf, ' ')
	}
	return append(buf, ' ')
}

func (h *Handler) appendAttr(buf []byte, prefix string, a slog.Attr) []byte {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return buf
	}
	if a.Value.Kind() == slog.KindGroup {
		if a.Key != "" {
			prefix += a.Key + "."
		}
		for _, member := range a.Value.Group() {
			buf = h.appendAttr(buf, prefix, member)
		}
		return buf
	}
	key := quote(prefix + a.Key)
	if h.opts.Color {
		key = "\x1b[2m" + key + "\x1b[0m"
	}
	buf = append(buf, ' ')
	buf = append(buf, key...)
	buf = append(buf, '=')
	return append(buf, formatValue(a.Value)...)
}

func formatValue(v slog.Value) string {
	switch v.Kind() {
	case slog.KindString:
		return quote(v.String())
	case slog.KindTime:
		return v.Time().Round(time.Second).Format(time.RFC3339)
	case slog.KindAny:
		if err, ok := v.Any().(error); ok {
			return quote(err.Error())
		}
		return quote(v.String())
	default:
		return v.String()
	}
}

// quote returns s unchanged when it is a bare logfmt value, otherwise a Go
// quoted string with control characters escaped.
func quote(s string) string {
	if s == "" {
		return `""`
	}
	if !utf8.ValidString(s) || strings.IndexFunc(s, func(r rune) bool {
		return r <= ' ' || r == '"' || r == '=' || r == '\\' || !unicode.IsPrint(r)
	}) >= 0 {
		return strconv.Quote(s)
	}
	return s
}

// escape keeps spaces in free text but escapes control and invalid characters.
func escape(s string) string {
	if utf8.ValidString(s) && strings.IndexFunc(s, func(r rune) bool { return r != ' ' && !unicode.IsPrint(r) }) < 0 {
		return s
	}
	q := strconv.Quote(s)
	return q[1 : len(q)-1]
}
