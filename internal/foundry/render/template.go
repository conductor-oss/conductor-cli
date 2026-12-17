package render

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/template"
	"text/template/parse"

	"github.com/conductor-oss/conductor-cli/internal/foundry/fault"
)

func parseFormat(format string) (*template.Template, bool, error) {
	body, tableMode := strings.CutPrefix(format, "table ")
	functions := template.FuncMap{
		"json": func(v any) (string, error) { data, err := json.Marshal(v); return string(data), err },
		"join": joinTemplate, "lower": strings.ToLower, "upper": strings.ToUpper,
	}
	t, err := template.New("format").Option("missingkey=error").Funcs(functions).Parse(body)
	if err != nil {
		return nil, false, fault.New(2, "invalid --format template: "+err.Error())
	}
	return t, tableMode, nil
}
func ValidateFormat(format string) error {
	if format == "" {
		return nil
	}
	t, table, err := parseFormat(format)
	if err == nil && table {
		_, err = templateHeaders(t)
	}
	return err
}
func templateOutput(w io.Writer, value any, m Mode) error {
	t, tableMode, err := parseFormat(m.Format)
	if err != nil {
		return err
	}
	object, err := publicValue(value)
	if err != nil {
		return err
	}
	items, ok := object.([]any)
	if !ok {
		items = []any{object}
	}
	var output bytes.Buffer
	rows := [][]string{}
	for _, item := range items {
		var row bytes.Buffer
		if err = t.Execute(&row, safeTemplateValue(item, m.ASCII)); err != nil {
			return fault.New(2, "cannot render --format: "+err.Error())
		}
		if tableMode {
			rows = append(rows, strings.Split(strings.TrimSuffix(row.String(), "\n"), "\t"))
			continue
		}
		output.Write(row.Bytes())
		if !strings.HasSuffix(row.String(), "\n") {
			output.WriteByte('\n')
		}
	}
	if !tableMode {
		_, err = w.Write(output.Bytes())
		return err
	}
	headers, err := templateHeaders(t)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if len(row) != len(headers) {
			return fault.New(2, "table format must produce one row with a fixed number of tab-separated columns per result")
		}
	}
	return collectionOutput(w, headers, rows, m)
}

// Table templates use field selectors and literal separators, so headers are
// deterministic even for an empty collection. Rich templates omit "table ".
func templateHeaders(t *template.Template) ([]string, error) {
	var b strings.Builder
	for _, node := range t.Root.Nodes {
		switch n := node.(type) {
		case *parse.TextNode:
			b.Write(n.Text)
		case *parse.ActionNode:
			if len(n.Pipe.Cmds) != 1 || len(n.Pipe.Cmds[0].Args) != 1 {
				return nil, fault.New(2, "table format requires simple field selectors")
			}
			field, ok := n.Pipe.Cmds[0].Args[0].(*parse.FieldNode)
			if !ok {
				return nil, fault.New(2, "table format requires simple field selectors")
			}
			b.WriteString(strings.ToUpper(strings.Join(field.Ident, ".")))
		default:
			return nil, fault.New(2, fmt.Sprintf("table format does not support %v; use a template without the table prefix", node.Type()))
		}
	}
	return strings.Split(strings.TrimSuffix(b.String(), "\n"), "\t"), nil
}

func safeTemplateValue(value any, ascii bool) any {
	switch v := value.(type) {
	case string:
		return Safe(v, ascii)
	case map[string]any:
		result := make(map[string]any, len(v))
		for key, child := range v {
			result[key] = safeTemplateValue(child, ascii)
		}
		return result
	case []any:
		result := make([]any, len(v))
		for i, child := range v {
			result[i] = safeTemplateValue(child, ascii)
		}
		return result
	default:
		return value
	}
}

func joinTemplate(values []any, separator string) (string, error) {
	parts := make([]string, len(values))
	for i, value := range values {
		s, ok := value.(string)
		if !ok {
			return "", errors.New("join requires an array of strings")
		}
		parts[i] = s
	}
	return strings.Join(parts, separator), nil
}
