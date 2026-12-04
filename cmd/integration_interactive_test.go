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
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

const anthropicDef = `{"name":"Anthropic","type":"anthropic","category":"AI_MODEL","enabled":true,"configuration":[
 {"fieldName":"api_key","fieldType":"PASSWORD","optional":false},
 {"fieldName":"endpoint","fieldType":"TEXT","optional":false},
 {"fieldName":"version","fieldType":"TEXT","optional":true}]}`

const bedrockDef = `{"name":"Bedrock","type":"aws_bedrock_anthropic","category":"AI_MODEL","configuration":[
 {"fieldName":"connectionType","fieldType":"DROPDOWN","valueOptions":[
   {"label":"Current Conductor Role","value":"CONDUCTOR_ROLE"},
   {"label":"Assume External Role","value":"EXTERNAL_ROLE"},
   {"label":"Access Key/Secret","value":"ACCESS_KEY"}]},
 {"fieldName":"region","fieldType":"TEXT"},
 {"fieldName":"user","fieldType":"TEXT","dependsOn":[{"fieldName":"connectionType","value":"ACCESS_KEY"}]},
 {"fieldName":"api_key","fieldType":"PASSWORD","dependsOn":[{"fieldName":"connectionType","value":"ACCESS_KEY"}]},
 {"fieldName":"roleArn","fieldType":"TEXT","dependsOn":[{"fieldName":"connectionType","value":"EXTERNAL_ROLE"}]},
 {"fieldName":"externalId","fieldType":"PASSWORD","dependsOn":[{"fieldName":"connectionType","value":"EXTERNAL_ROLE"}]}]}`

const stripeDef = `{"name":"Stripe","type":"stripe","category":"MCP","enabled":true,"configuration":[
 {"fieldName":"api_key","fieldType":"PASSWORD"}]}`

func mustFields(t *testing.T, s string) providerFields {
	t.Helper()
	var d providerFields
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// fakePrompter answers lines from input and secrets from secrets, recording every prompt it shows.
func fakePrompter(input string, secrets ...string) (*prompter, *bytes.Buffer) {
	out := &bytes.Buffer{}
	return &prompter{
		in:  bufio.NewReader(strings.NewReader(input)),
		out: out,
		readSecret: func(prompt string) (string, error) {
			out.WriteString(prompt)
			s := secrets[0]
			secrets = secrets[1:]
			return s, nil
		},
		readFile: func(string) ([]byte, error) { return []byte("{}"), nil },
	}, out
}

func useFakePrompter(t *testing.T, p *prompter) {
	t.Helper()
	previous := openCreatePrompter
	openCreatePrompter = func(*cobra.Command) (*prompter, error) { return p, nil }
	t.Cleanup(func() { openCreatePrompter = previous })
}

type recordedCall struct {
	method, path string
	body         map[string]any
}

// providerServer serves the given definitions and records every call. createStatus answers the
// connection POST.
func providerServer(t *testing.T, createStatus int, defs ...string) *[]recordedCall {
	t.Helper()
	var calls []recordedCall
	integrationTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		calls = append(calls, recordedCall{r.Method, r.URL.Path, body})
		switch {
		case r.URL.Path == "/integrations/def":
			fmt.Fprint(w, "["+strings.Join(defs, ",")+"]")
		case strings.HasPrefix(r.URL.Path, "/integrations/def/"):
			for _, d := range defs {
				if strings.Contains(d, `"type":"`+strings.TrimPrefix(r.URL.Path, "/integrations/def/")+`"`) {
					fmt.Fprint(w, d)
					return
				}
			}
			w.WriteHeader(http.StatusNotFound)
		case strings.HasSuffix(r.URL.Path, "/integration/all"):
			fmt.Fprint(w, `["claude-b","claude-a"]`)
		case r.Method == "POST" && strings.Contains(r.URL.Path, "/integration/"):
			w.WriteHeader(http.StatusOK)
		case r.Method == "GET":
			w.WriteHeader(http.StatusNotFound)
		case r.Method == "POST":
			w.WriteHeader(createStatus)
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	})
	return &calls
}

func findCall(calls []recordedCall, method, path string) *recordedCall {
	for i := range calls {
		if calls[i].method == method && calls[i].path == path {
			return &calls[i]
		}
	}
	return nil
}

func TestCollectAnthropic(t *testing.T) {
	p, out := fakePrompter("\n", "sk-ant-secret")
	cfg, err := collectIntegrationConfig(mustFields(t, anthropicDef), nil, false, p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg["api_key"] != "sk-ant-secret" || cfg["endpoint"] != "https://api.anthropic.com" {
		t.Fatalf("got %v", cfg)
	}
	if _, asked := cfg["version"]; asked || strings.Contains(out.String(), "version") {
		t.Fatal("optional field asked without --advanced")
	}
	if strings.Contains(out.String(), "sk-ant-secret") {
		t.Fatal("secret echoed")
	}
}

func TestCollectBedrockFollowsDependsOn(t *testing.T) {
	// 2 = EXTERNAL_ROLE, then region and roleArn; externalId is hidden.
	p, out := fakePrompter("2\nus-east-1\narn:aws:iam::1:role/x\n", "ext-id")
	cfg, err := collectIntegrationConfig(mustFields(t, bedrockDef), nil, false, p)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"connectionType": "EXTERNAL_ROLE", "region": "us-east-1",
		"roleArn": "arn:aws:iam::1:role/x", "externalId": "ext-id"}
	for k, v := range want {
		if cfg[k] != v {
			t.Fatalf("%s: got %v want %v (all %v)", k, cfg[k], v, cfg)
		}
	}
	if _, ok := cfg["user"]; ok || strings.Contains(out.String(), "api_key") {
		t.Fatal("ACCESS_KEY fields asked for EXTERNAL_ROLE")
	}
}

func TestCollectRefusesSecretOrUnknownPreset(t *testing.T) {
	p, _ := fakePrompter("")
	if _, err := collectIntegrationConfig(mustFields(t, anthropicDef), map[string]string{"api_key": "x"}, false, p); err == nil {
		t.Fatal("a secret passed with --set must be refused")
	}
	if _, err := collectIntegrationConfig(mustFields(t, anthropicDef), map[string]string{"nope": "x"}, false, p); err == nil {
		t.Fatal("an unknown field must be refused")
	}
}

func TestCollectGivesUpAfterThreeBlankAnswers(t *testing.T) {
	p, _ := fakePrompter("", "", "", "")
	if _, err := collectIntegrationConfig(mustFields(t, anthropicDef), nil, false, p); err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("got %v", err)
	}
}

func TestParseModelChoice(t *testing.T) {
	av := []string{"a", "b", "c"}
	if got, _ := parseModelChoice("", av); len(got) != 3 {
		t.Fatal("empty = all")
	}
	if got, _ := parseModelChoice("1, 3", av); strings.Join(got, ",") != "a,c" {
		t.Fatalf("got %v", got)
	}
	if got, _ := parseModelChoice("none", av); got != nil {
		t.Fatal("none = nothing")
	}
	if _, err := parseModelChoice("4", av); err == nil {
		t.Fatal("out of range accepted")
	}
}

func TestInteractiveCreateModeSelection(t *testing.T) {
	providerServer(t, http.StatusOK)
	for _, tc := range []struct {
		args    []string
		wantErr string
	}{
		{[]string{"create", "-i", `{"name":"x"}`}, "can't be combined"},
		{[]string{"create", "--type", "anthropic", "--file", "c.json"}, "can't be combined"},
		{[]string{"create", "--interactive=false", "--type", "anthropic"}, "--type needs interactive mode"},
	} {
		if _, err := runIntegration("", tc.args...); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
			t.Errorf("%v: got %v, want %q", tc.args, err, tc.wantErr)
		}
	}
	// Without a terminal, a bare create still reads JSON from stdin.
	if _, err := runIntegration(`{"name":"sample","type":"stripe","category":"MCP"}`, "create"); err != nil {
		t.Fatalf("stdin JSON: %v", err)
	}
}

func TestInteractiveCreateAnthropicAddsChosenModel(t *testing.T) {
	calls := providerServer(t, http.StatusOK, anthropicDef)
	// Enter keeps the name, Enter keeps the endpoint, 2 picks claude-b from [claude-a, claude-b].
	p, prompts := fakePrompter("\n\n2\n", "sk-ant-secret")
	useFakePrompter(t, p)

	out, err := runIntegration("", "create", "-i", "--type", "anthropic")
	if err != nil {
		t.Fatalf("%v\n%s", err, prompts)
	}
	create := findCall(*calls, "POST", "/integrations/provider/anthropic")
	if create == nil || findCall(*calls, "POST", "/integrations/provider/anthropic/integration/claude-b") == nil {
		t.Fatalf("missing calls: %+v", *calls)
	}
	cfg, _ := create.body["configuration"].(map[string]any)
	if create.body["category"] != "AI_MODEL" || cfg["api_key"] != "sk-ant-secret" || cfg["endpoint"] != "https://api.anthropic.com" ||
		create.body["description"] != "Anthropic (added with conductor integration create)" {
		t.Fatalf("create body: %v", create.body)
	}
	if strings.Contains(prompts.String()+out, "sk-ant-secret") {
		t.Fatal("secret printed")
	}
	var result struct {
		Name   string   `json:"name"`
		Models []string `json:"models"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil || result.Name != "anthropic" || strings.Join(result.Models, ",") != "claude-b" {
		t.Fatalf("result %q (%v)", out, err)
	}
}

func TestInteractiveCreatePicksTypeAndSkipsModelsForOtherCategories(t *testing.T) {
	calls := providerServer(t, http.StatusOK, anthropicDef, stripeDef)
	// Types are listed by category: 1. anthropic (AI_MODEL), 2. stripe (MCP).
	p, prompts := fakePrompter("2\npayments\n", "sk_test")
	useFakePrompter(t, p)

	if _, err := runIntegration("", "create", "-i"); err != nil {
		t.Fatalf("%v\n%s", err, prompts)
	}
	if findCall(*calls, "POST", "/integrations/provider/payments") == nil {
		t.Fatalf("missing create: %+v", *calls)
	}
	for _, c := range *calls {
		if strings.Contains(c.path, "/integration/") {
			t.Fatalf("models touched for an MCP provider: %s %s", c.method, c.path)
		}
	}
}

func TestInteractiveCreateChecksNameBeforeAskingForSecrets(t *testing.T) {
	integrationTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/integrations/def/anthropic" {
			fmt.Fprint(w, anthropicDef)
		}
		// Any other GET answers 200: the connection already exists.
	})
	p, prompts := fakePrompter("\n")
	useFakePrompter(t, p)
	if _, err := runIntegration("", "create", "-i", "--type", "anthropic"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(prompts.String(), "hidden") {
		t.Fatal("asked for a secret before checking the name")
	}
}

func TestInteractiveCreateRefusesUnofferedModel(t *testing.T) {
	calls := providerServer(t, http.StatusOK, anthropicDef)
	p, _ := fakePrompter("\n\n", "sk")
	useFakePrompter(t, p)
	_, err := runIntegration("", "create", "-i", "--type", "anthropic", "--model", "claude-z")
	if err == nil || !strings.Contains(err.Error(), "not offered") {
		t.Fatalf("got %v", err)
	}
	for _, c := range *calls {
		if c.method == "POST" && strings.Contains(c.path, "/integration/") {
			t.Fatal("added a model after refusing one")
		}
	}
}

func TestModelCommands(t *testing.T) {
	calls := providerServer(t, http.StatusOK)
	out, err := runIntegration("", "models", "anthropic", "--available")
	if err != nil || !strings.Contains(out, `"claude-a"`) {
		t.Fatalf("models --available: %q %v", out, err)
	}
	if _, err := runIntegration("", "add-model", "anthropic"); err == nil || !strings.Contains(err.Error(), "--model") {
		t.Fatalf("add-model without --model: %v", err)
	}
	if _, err := runIntegration("", "add-model", "anthropic", "--model", "claude-a"); err != nil {
		t.Fatal(err)
	}
	if findCall(*calls, "POST", "/integrations/provider/anthropic/integration/claude-a") == nil {
		t.Fatalf("model not added: %+v", *calls)
	}
}
