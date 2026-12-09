/*
 * Copyright 2026 Conductor Authors.
 * <p>
 * Licensed under the Apache License, Version 2.0 (the "License"); you may not use this file except in compliance with
 * the License. You may obtain a copy of the License at
 * <p>
 * http://www.apache.org/licenses/LICENSE-2.0
 * <p>
 * Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on
 * an "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the
 * specific language governing permissions and limitations under the License.
 */

package cmd

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	neturl "net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/conductor-oss/conductor-cli/internal"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// Interactive `integration create` asks for each field the provider's definition declares and then
// saves the connection the same way as the JSON form. PASSWORD and FILE fields are secret: they are
// read only from a hidden prompt or a local file, never from flags, and never printed.

const aiModelCategory = "AI_MODEL"

type integrationField struct {
	FieldName    string `json:"fieldName"`
	FieldType    string `json:"fieldType"`
	Label        string `json:"label"`
	DefaultValue string `json:"defaultValue"`
	Optional     bool   `json:"optional"`
	ValueOptions []struct {
		Label string `json:"label"`
		Value string `json:"value"`
	} `json:"valueOptions"`
	DependsOn []struct {
		FieldName string `json:"fieldName"`
		Value     string `json:"value"`
	} `json:"dependsOn"`
}

type providerFields struct {
	connectionSummary
	Configuration []integrationField `json:"configuration"`
}

type connectionModel struct {
	API         string `json:"api"`
	Description string `json:"description,omitempty"`
	Enabled     bool   `json:"enabled"`
}

// knownFieldDefaults fills in public endpoints the server's definitions leave blank.
var knownFieldDefaults = map[string]string{
	"anthropic.endpoint": "https://api.anthropic.com",
	"openai.endpoint":    "https://api.openai.com/v1",
}

func (f integrationField) secret() bool { return f.FieldType == "PASSWORD" || f.FieldType == "FILE" }

func (f integrationField) label() string {
	if f.Label != "" {
		return f.Label
	}
	return f.FieldName
}

func (f integrationField) applies(cfg map[string]any) bool {
	for _, d := range f.DependsOn {
		if fmt.Sprint(cfg[d.FieldName]) != d.Value {
			return false
		}
	}
	return true
}

// prompter reads answers. Secrets go through readSecret, which never echoes.
type prompter struct {
	in         *bufio.Reader
	out        io.Writer
	readSecret func(prompt string) (string, error)
	readFile   func(path string) ([]byte, error)
}

func (p *prompter) line(prompt string) (string, error) {
	_, _ = fmt.Fprint(p.out, prompt)
	s, err := p.in.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || s == "") {
		return strings.TrimSpace(s), err
	}
	return strings.TrimSpace(s), nil
}

// interactiveOnlyFlags take effect only in interactive mode, so setting one turns it on.
var interactiveOnlyFlags = []string{"type", "name", "description", "set", "advanced", "model"}

func addInteractiveCreateFlags(c *cobra.Command) {
	c.Flags().BoolP("interactive", "i", false, "Ask for each field instead of reading JSON")
	c.Flags().String("type", "", "Interactive: provider type, e.g. anthropic, openai (asked when omitted)")
	c.Flags().String("name", "", "Interactive: connection name (default: the type)")
	c.Flags().String("description", "", "Interactive: description")
	c.Flags().StringArray("set", nil, "Interactive: non-secret field value as field=value (repeatable)")
	c.Flags().Bool("advanced", false, "Interactive: also ask for optional fields")
	c.Flags().StringArray("model", nil, "Interactive, AI model providers: model id to add (repeatable); default: choose from the key's list")
}

// wantsInteractiveCreate is true for --interactive or any interactive-only flag, and for a bare
// `create` typed in a terminal, which would otherwise wait for JSON on stdin.
func wantsInteractiveCreate(c *cobra.Command, a []string) (bool, error) {
	flags := c.Flags()
	file, _ := flags.GetString("file")
	hasJSON := len(a) > 0 || file != ""
	set := changedInteractiveOnlyFlags(c)
	interactive, _ := flags.GetBool("interactive")
	switch {
	case flags.Changed("interactive") && !interactive:
		if len(set) > 0 {
			return false, fmt.Errorf("%s needs interactive mode", set[0])
		}
		return false, nil
	case (interactive || len(set) > 0) && hasJSON:
		return false, errors.New("interactive mode can't be combined with JSON or --file")
	case interactive || len(set) > 0:
		return true, nil
	}
	in, ok := c.InOrStdin().(*os.File)
	return !hasJSON && ok && term.IsTerminal(int(in.Fd())), nil
}

// changedInteractiveOnlyFlags lists the interactive-only flags set on c, as --name.
func changedInteractiveOnlyFlags(c *cobra.Command) []string {
	var set []string
	for _, name := range interactiveOnlyFlags {
		if c.Flags().Changed(name) {
			set = append(set, "--"+name)
		}
	}
	return set
}

// openCreatePrompter returns the terminal prompter. Tests replace it.
var openCreatePrompter = func(c *cobra.Command) (*prompter, error) {
	in, ok := c.InOrStdin().(*os.File)
	if !ok || !term.IsTerminal(int(in.Fd())) {
		return nil, errors.New("interactive create needs a terminal: it reads secrets with a hidden prompt. " +
			"Pass JSON or --file instead, with secrets as $.env.VAR")
	}
	out := c.ErrOrStderr()
	return &prompter{
		in:  bufio.NewReader(in),
		out: out,
		readSecret: func(prompt string) (string, error) {
			_, _ = fmt.Fprint(out, prompt)
			b, err := term.ReadPassword(int(in.Fd()))
			_, _ = fmt.Fprintln(out)
			return string(b), err
		},
		readFile: os.ReadFile,
	}, nil
}

func createConnectionInteractively(c *cobra.Command, p *prompter) (any, error) {
	flags := c.Flags()
	t, _ := flags.GetString("type")
	name, _ := flags.GetString("name")
	description, _ := flags.GetString("description")
	sets, _ := flags.GetStringArray("set")
	advanced, _ := flags.GetBool("advanced")
	models, _ := flags.GetStringArray("model")

	def, err := interactiveProviderDefinition(c, p, t)
	if err != nil {
		return nil, err
	}
	if len(models) > 0 && def.Category != aiModelCategory {
		return nil, fmt.Errorf("--model applies to AI model providers; %s is %s", def.Type, def.Category)
	}
	if name, err = askConnectionName(p, name, def.Type); err != nil {
		return nil, err
	}
	// Check the name before asking for secrets the user would have to type again.
	if err = ensureNewConnection(c, name, def.Type); err != nil {
		return nil, err
	}
	preset, err := parseSetFlags(sets)
	if err != nil {
		return nil, err
	}
	cfg, err := collectIntegrationConfig(def, preset, advanced, p)
	if err != nil {
		return nil, err
	}
	// Orkes stores description as NOT NULL, so a missing one fails the create with HTTP 500.
	if description == "" {
		description = def.Name + " (added with conductor integration create)"
	}
	raw, err := marshalFields(map[string]any{"name": name, "type": def.Type, "category": def.Category, "enabled": true,
		"description": description, "configuration": cfg})
	if err != nil {
		return nil, err
	}
	if err = saveNewConnection(c, raw, name, def.Type); err != nil {
		return nil, err
	}
	_, _ = fmt.Fprintf(p.out, "✓ Created integration %s (%s)\n", name, def.Type)
	result := map[string]any{"name": name, "type": def.Type}
	if def.Category != aiModelCategory {
		return result, nil
	}
	added, err := chooseAndAddModels(c, p, name, models)
	result["models"] = added
	if err != nil {
		return nil, err
	}
	return result, nil
}

// interactiveProviderDefinition loads the definition of provider type t,
// asking for the type when t is empty.
func interactiveProviderDefinition(c *cobra.Command, p *prompter, t string) (providerFields, error) {
	var def providerFields
	if t == "" {
		var err error
		if t, err = chooseProviderType(c, p); err != nil {
			return def, err
		}
	}
	if err := internal.Transport().DoJSON(c.Context(), "GET", "/integrations/def/"+neturl.PathEscape(t), nil, &def); err != nil {
		return def, integrationRequestError("definition lookup", t, err)
	}
	if def.Type == "" {
		def.Type = t
	}
	return def, nil
}

// askConnectionName returns name, or asks for one, defaulting to the provider type.
func askConnectionName(p *prompter, name, providerType string) (string, error) {
	if name != "" {
		return name, nil
	}
	answer, err := p.line(fmt.Sprintf("Connection name [%s]: ", providerType))
	if err != nil {
		return "", err
	}
	if answer == "" {
		return providerType, nil
	}
	return answer, nil
}

// parseSetFlags turns --set field=value flags into a map.
func parseSetFlags(sets []string) (map[string]string, error) {
	preset := map[string]string{}
	for _, kv := range sets {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return nil, fmt.Errorf("--set expects field=value, got %q", kv)
		}
		preset[k] = v
	}
	return preset, nil
}

// marshalFields encodes each value of body as JSON.
func marshalFields(body map[string]any) (map[string]json.RawMessage, error) {
	raw := map[string]json.RawMessage{}
	for k, v := range body {
		encoded, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		raw[k] = encoded
	}
	return raw, nil
}

// chooseAndAddModels adds models to the new AI model connection name. With no
// --model, it asks which of the key's models to add.
func chooseAndAddModels(c *cobra.Command, p *prompter, name string, models []string) ([]string, error) {
	available, listErr := availableModels(c, name)
	if listErr != nil {
		_, _ = fmt.Fprintf(p.out, "Couldn't list the models this key offers (%v). If the key is wrong, update it with conductor integration update.\n", listErr)
	}
	if len(models) == 0 && len(available) > 0 {
		for i, m := range available {
			_, _ = fmt.Fprintf(p.out, "  %d. %s\n", i+1, m)
		}
		for {
			answer, err := p.line("Models to add (numbers like 1,3 · all · none) [all]: ")
			if err != nil {
				return nil, err
			}
			if models, err = parseModelChoice(answer, available); err == nil {
				break
			}
			_, _ = fmt.Fprintln(p.out, err)
		}
	}
	return addModels(c, p.out, name, models, available)
}

// chooseProviderType lists the server's enabled provider types and asks for one by number or type.
func chooseProviderType(c *cobra.Command, p *prompter) (string, error) {
	var rows []connectionSummary
	if err := internal.Transport().DoJSON(c.Context(), "GET", "/integrations/def", nil, &rows); err != nil {
		return "", integrationRequestError("type listing", "", err)
	}
	enabled := enabledProviderTypes(rows)
	if len(enabled) == 0 {
		return "", errors.New("this server offers no enabled integration types")
	}
	for i, r := range enabled {
		_, _ = fmt.Fprintf(p.out, "  %d. %s (%s, %s)\n", i+1, r.Name, r.Type, r.Category)
	}
	for range 3 {
		answer, err := p.line("Provider type (number or type): ")
		if err != nil {
			return "", err
		}
		if t, ok := matchProviderType(answer, enabled); ok {
			return t, nil
		}
		_, _ = fmt.Fprintln(p.out, "Pick a number or a type from the list.")
	}
	return "", errors.New("no provider type chosen")
}

// enabledProviderTypes keeps the enabled rows, sorted by category, then type.
func enabledProviderTypes(rows []connectionSummary) []connectionSummary {
	enabled := rows[:0]
	for _, r := range rows {
		if r.Enabled {
			enabled = append(enabled, r)
		}
	}
	sort.Slice(enabled, func(i, j int) bool {
		if enabled[i].Category != enabled[j].Category {
			return enabled[i].Category < enabled[j].Category
		}
		return enabled[i].Type < enabled[j].Type
	})
	return enabled
}

// matchProviderType resolves answer, a 1-based number or a type, against enabled.
func matchProviderType(answer string, enabled []connectionSummary) (string, bool) {
	if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(enabled) {
		return enabled[n-1].Type, true
	}
	for _, r := range enabled {
		if strings.EqualFold(answer, r.Type) {
			return r.Type, true
		}
	}
	return "", false
}

// collectIntegrationConfig asks for each field the definition needs, in order. preset holds
// non-secret values from --set; a secret there is refused.
func collectIntegrationConfig(def providerFields, preset map[string]string, advanced bool, p *prompter) (map[string]any, error) {
	byName := map[string]integrationField{}
	for _, f := range def.Configuration {
		byName[f.FieldName] = f
	}
	for k := range preset {
		f, ok := byName[k]
		if !ok {
			return nil, fmt.Errorf("%s has no field %q", def.Type, k)
		}
		if f.secret() {
			return nil, fmt.Errorf("%s is secret: it is asked for with a hidden prompt, never passed with --set", k)
		}
	}

	cfg := map[string]any{}
	for _, f := range def.Configuration {
		if !f.applies(cfg) {
			continue
		}
		if v, ok := preset[f.FieldName]; ok {
			cfg[f.FieldName] = v
			continue
		}
		if f.Optional && !advanced {
			continue
		}
		val, err := askField(def.Type, f, p)
		if err != nil {
			return nil, err
		}
		if val != "" {
			cfg[f.FieldName] = val
		}
	}
	return cfg, nil
}

// askField asks for one field until it gets a usable answer, at most three times.
func askField(providerType string, f integrationField, p *prompter) (string, error) {
	label := f.label()
	optional := ""
	if f.Optional {
		optional = " (optional, Enter to skip)"
	}
	for range 3 {
		val, retry, err := askFieldOnce(providerType, f, p, label, optional)
		if err != nil {
			return "", fmt.Errorf("reading %s: %w", label, err)
		}
		if retry {
			continue
		}
		if val != "" || f.Optional {
			return val, nil
		}
		_, _ = fmt.Fprintf(p.out, "%s is required.\n", label)
	}
	return "", fmt.Errorf("%s is required", label)
}

// askFieldOnce asks for f once. retry is true when the answer was unusable and
// the user has been told why.
func askFieldOnce(providerType string, f integrationField, p *prompter, label, optional string) (val string, retry bool, err error) {
	switch f.FieldType {
	case "PASSWORD":
		val, err = p.readSecret(fmt.Sprintf("%s%s (hidden): ", label, optional))
		return strings.TrimSpace(val), false, err
	case "FILE":
		val, err = askFileField(p, label, optional)
		return val, false, err
	case "DROPDOWN":
		return askDropdownField(p, f, label)
	default:
		val, err = askTextField(providerType, f, p, label, optional)
		return val, false, err
	}
}

// askFileField asks for a path and returns the file's contents.
func askFileField(p *prompter, label, optional string) (string, error) {
	path, err := p.line(fmt.Sprintf("%s, path to the file%s: ", label, optional))
	if err != nil || path == "" {
		return "", err
	}
	b, err := p.readFile(path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// askDropdownField lists f's options and asks for one by number, defaulting to the first.
func askDropdownField(p *prompter, f integrationField, label string) (val string, retry bool, err error) {
	_, _ = fmt.Fprintf(p.out, "%s:\n", label)
	for i, o := range f.ValueOptions {
		_, _ = fmt.Fprintf(p.out, "  %d. %s\n", i+1, o.Label)
	}
	answer, err := p.line("Choose [1]: ")
	if err != nil || len(f.ValueOptions) == 0 {
		return "", false, err
	}
	if answer == "" {
		return f.ValueOptions[0].Value, false, nil
	}
	if n, convErr := strconv.Atoi(answer); convErr == nil && n >= 1 && n <= len(f.ValueOptions) {
		return f.ValueOptions[n-1].Value, false, nil
	}
	_, _ = fmt.Fprintln(p.out, "Pick a number from the list.")
	return "", true, nil
}

// askTextField asks for a plain value, offering the field's or a known default.
func askTextField(providerType string, f integrationField, p *prompter, label, optional string) (string, error) {
	dflt := f.DefaultValue
	if dflt == "" {
		dflt = knownFieldDefaults[strings.ToLower(providerType)+"."+f.FieldName]
	}
	prompt := fmt.Sprintf("%s%s: ", label, optional)
	if dflt != "" {
		prompt = fmt.Sprintf("%s [%s]: ", label, dflt)
	}
	val, err := p.line(prompt)
	if err == nil && val == "" {
		val = dflt
	}
	return val, err
}

func availableModels(c *cobra.Command, name string) ([]string, error) {
	var models []string
	if err := internal.Transport().DoJSON(c.Context(), "GET", integrationPath(name)+"/integration/all", nil, &models); err != nil {
		return nil, integrationRequestError("model listing", "", err)
	}
	sort.Strings(models)
	return models, nil
}

// parseModelChoice turns "1,3", "all" or "" (all) into model ids, and "none" into nothing.
func parseModelChoice(answer string, available []string) ([]string, error) {
	answer = strings.TrimSpace(strings.ToLower(answer))
	if answer == "" || answer == "all" {
		return available, nil
	}
	if answer == "none" {
		return nil, nil
	}
	var out []string
	for part := range strings.SplitSeq(answer, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 || n > len(available) {
			return nil, fmt.Errorf("%q is not a number from the list", strings.TrimSpace(part))
		}
		out = append(out, available[n-1])
	}
	return out, nil
}

// addModels registers models under a connection. When the key's list is known, ids it doesn't
// offer are refused before anything is added.
func addModels(c *cobra.Command, out io.Writer, name string, models, available []string) ([]string, error) {
	if len(available) > 0 {
		offered := map[string]bool{}
		for _, m := range available {
			offered[m] = true
		}
		for _, m := range models {
			if !offered[m] {
				return nil, fmt.Errorf("model %q is not offered by this key; see conductor integration models %s --available", m, name)
			}
		}
	}
	added := []string{}
	for _, m := range models {
		body := map[string]any{"enabled": true, "description": m}
		if err := internal.Transport().DoJSON(c.Context(), "POST", integrationPath(name)+"/integration/"+neturl.PathEscape(m), body, nil); err != nil {
			return added, integrationRequestError("model "+m, "", err)
		}
		_, _ = fmt.Fprintf(out, "✓ Added model %s\n", m)
		added = append(added, m)
	}
	return added, nil
}

func listConnectionModels(c *cobra.Command, a []string) (any, error) {
	if available, _ := c.Flags().GetBool("available"); available {
		return availableModels(c, a[0])
	}
	models := []connectionModel{}
	if err := internal.Transport().DoJSON(c.Context(), "GET", integrationPath(a[0])+"/integration", nil, &models); err != nil {
		return nil, integrationRequestError("model listing", "", err)
	}
	return models, nil
}

func addConnectionModels(c *cobra.Command, a []string) (any, error) {
	models, _ := c.Flags().GetStringArray("model")
	if len(models) == 0 {
		return nil, fmt.Errorf("pass --model <id> (repeatable); see conductor integration models %s --available", a[0])
	}
	available, err := availableModels(c, a[0])
	if err != nil {
		_, _ = fmt.Fprintf(c.ErrOrStderr(), "Couldn't list the models this key offers (%v); adding without checking.\n", err)
	}
	added, err := addModels(c, c.ErrOrStderr(), a[0], models, available)
	if err != nil {
		return nil, err
	}
	return map[string]any{"name": a[0], "models": added}, nil
}
