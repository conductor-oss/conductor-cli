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

package taskworker

import (
	"context"
	// #nosec G501 -- Legacy JavaScript checksum API; not used for authentication.
	"crypto/md5"
	// #nosec G505 -- Legacy JavaScript checksum API; not used for authentication.
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/dop251/goja"
	log "github.com/sirupsen/logrus"
)

// gojaResult is the JSON contract a JavaScript worker returns from its script.
type gojaResult struct {
	Status string         `json:"status"`
	Body   map[string]any `json:"body"`
}

// GojaHandler runs a JavaScript worker in the CLI's embedded interpreter.
//
// The program is compiled once and each task gets a fresh goja.Runtime: Runtimes are not
// safe for concurrent use, and a Handler is shared across the goroutines of a batch poll.
type GojaHandler struct {
	program *goja.Program
}

// NewGojaHandler compiles script for repeated execution. name appears in stack traces.
func NewGojaHandler(script, name string) (*GojaHandler, error) {
	program, err := goja.Compile(name, script, false)
	if err != nil {
		return nil, fmt.Errorf("error compiling JavaScript worker: %w", err)
	}
	return &GojaHandler{program: program}, nil
}

func (h *GojaHandler) Handle(ctx context.Context, t Task) Result {
	log.Infof("Processing task: %s (workflow: %s)", t.ID, t.WorkflowID)

	vm := goja.New()

	var taskObj any
	if err := json.Unmarshal(t.Raw, &taskObj); err != nil {
		log.Errorf("Error unmarshaling task: %v", err)
		return gojaFailure(fmt.Sprintf("Error unmarshaling task: %v", err))
	}

	dollarObj := vm.NewObject()
	if err := dollarObj.Set("task", taskObj); err != nil {
		log.Errorf("Error setting task in $: %v", err)
		return gojaFailure(fmt.Sprintf("Error setting task: %v", err))
	}
	if err := vm.Set("$", dollarObj); err != nil {
		log.Errorf("Error setting $ object: %v", err)
		return gojaFailure(fmt.Sprintf("Error setting $ object: %v", err))
	}

	injectUtilities(ctx, vm)

	value, err := vm.RunProgram(h.program)
	if err != nil {
		log.Errorf("Error executing script for task %s: %v", t.ID, err)
		return gojaFailure(fmt.Sprintf("Script execution error: %v", err))
	}

	return gojaResultToResult(value)
}

// gojaFailure builds the failure shape JavaScript workers have always produced: the
// message lands under an "error" output key rather than in ReasonForIncompletion, which
// workflows may read as ${task.output.error}.
func gojaFailure(reason string) Result {
	return Result{Status: StatusFailed, Output: map[string]any{"error": reason}}
}

// gojaResultToResult interprets whatever the script returned.
//
// A script may return {status, body}, or any other value, or nothing at all; each case
// has an established meaning that workflows depend on. Note that the status is passed
// through verbatim — unlike stdio workers, JavaScript workers may return statuses the
// CLI does not model, such as FAILED_WITH_TERMINAL_ERROR.
func gojaResultToResult(value goja.Value) Result {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return Result{Status: StatusCompleted, Output: map[string]any{}}
	}

	exported := value.Export()
	resultBytes, err := json.Marshal(exported)
	if err != nil {
		log.Errorf("Error marshaling script result: %v", err)
		return Result{Status: StatusCompleted, Output: map[string]any{}}
	}

	var parsed gojaResult
	if err := json.Unmarshal(resultBytes, &parsed); err != nil || parsed.Status == "" {
		log.Warnf("Script result not in expected format, treating as completed")
		return Result{Status: StatusCompleted, Output: map[string]any{"result": exported}}
	}

	body := parsed.Body
	if body == nil {
		body = make(map[string]any)
	}
	return Result{Status: Status(parsed.Status), Output: body}
}

// Utilities are installed on fresh objects before user code runs, so the fixed
// property names are writable and Set cannot encounter a script-defined setter.
func injectUtilities(ctx context.Context, vm *goja.Runtime) {
	// HTTP utilities
	httpObj := vm.NewObject()
	_ = httpObj.Set("get", func(url string, headers map[string]any) map[string]any {
		return httpRequest(ctx, "GET", url, headers, "")
	})
	_ = httpObj.Set("post", func(url string, headers map[string]any, body string) map[string]any {
		return httpRequest(ctx, "POST", url, headers, body)
	})
	_ = httpObj.Set("put", func(url string, headers map[string]any, body string) map[string]any {
		return httpRequest(ctx, "PUT", url, headers, body)
	})
	_ = httpObj.Set("delete", func(url string, headers map[string]any) map[string]any {
		return httpRequest(ctx, "DELETE", url, headers, "")
	})
	_ = vm.Set("http", httpObj)

	// Crypto utilities
	cryptoObj := vm.NewObject()
	_ = cryptoObj.Set("md5", func(text string) string {
		// #nosec G401 -- Legacy JavaScript checksum API; not used for authentication.
		hash := md5.Sum([]byte(text))
		return hex.EncodeToString(hash[:])
	})
	_ = cryptoObj.Set("sha1", func(text string) string {
		// #nosec G401 -- Legacy JavaScript checksum API; not used for authentication.
		hash := sha1.Sum([]byte(text))
		return hex.EncodeToString(hash[:])
	})
	_ = cryptoObj.Set("sha256", func(text string) string {
		hash := sha256.Sum256([]byte(text))
		return hex.EncodeToString(hash[:])
	})
	_ = cryptoObj.Set("base64Encode", func(text string) string {
		return base64.StdEncoding.EncodeToString([]byte(text))
	})
	_ = cryptoObj.Set("base64Decode", func(text string) string {
		decoded, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			return ""
		}
		return string(decoded)
	})
	_ = vm.Set("crypto", cryptoObj)

	// Utility functions
	utilObj := vm.NewObject()
	_ = utilObj.Set("sleep", func(ms int) {
		time.Sleep(time.Duration(ms) * time.Millisecond)
	})
	_ = utilObj.Set("uuid", func() string {
		return fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid())
	})
	_ = utilObj.Set("env", os.Getenv)
	_ = vm.Set("util", utilObj)

	// String utilities
	stringObj := vm.NewObject()
	_ = stringObj.Set("toUpper", strings.ToUpper)
	_ = stringObj.Set("toLower", strings.ToLower)
	_ = stringObj.Set("trim", strings.TrimSpace)
	_ = stringObj.Set("split", strings.Split)
	_ = stringObj.Set("join", strings.Join)
	_ = stringObj.Set("replace", strings.ReplaceAll)
	_ = stringObj.Set("contains", strings.Contains)
	_ = stringObj.Set("hasPrefix", strings.HasPrefix)
	_ = stringObj.Set("hasSuffix", strings.HasSuffix)
	_ = vm.Set("str", stringObj)
}

func httpRequest(ctx context.Context, method, url string, headers map[string]any, body string) map[string]any {
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return map[string]any{
			"error":  err.Error(),
			"status": 0,
		}
	}

	for key, value := range headers {
		if strVal, ok := value.(string); ok {
			req.Header.Set(key, strVal)
		}
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return map[string]any{
			"error":  err.Error(),
			"status": 0,
		}
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return map[string]any{
			"error":  err.Error(),
			"status": resp.StatusCode,
		}
	}

	var jsonBody any
	if err := json.Unmarshal(respBody, &jsonBody); err == nil {
		return map[string]any{
			"status": resp.StatusCode,
			"body":   jsonBody,
			"text":   string(respBody),
		}
	}

	return map[string]any{
		"status": resp.StatusCode,
		"text":   string(respBody),
	}
}
