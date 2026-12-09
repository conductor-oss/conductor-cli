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
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/charmbracelet/fang"
	"github.com/conductor-oss/conductor-cli/internal/cliconfig"
	"github.com/conductor-sdk/conductor-go/sdk/authentication"
	"github.com/conductor-sdk/conductor-go/sdk/settings"
	"github.com/spf13/cobra"
	"golang.org/x/term"
	"gopkg.in/yaml.v3"
)

const (
	loginDefaultServer = "https://developer.orkescloud.com"
	loginCallbackPath  = "/callback"
	loginApprovePath   = "/cli/approve"
	loginMaxBody       = 16 << 10
)

var (
	loginNoBrowser bool
	loginTimeout   time.Duration
	apiKeyAppName  string
)

// authCmd groups the commands that give the CLI credentials for a server.
var authCmd = &cobra.Command{
	Use:     "auth",
	Short:   "Get credentials for a Conductor server",
	GroupID: "config",
}

var createAPIKeyCmd = &cobra.Command{
	Use:   "create-api-key",
	Short: "Create an application access key from the browser and save it as a profile",
	Long: `Sign in to an Orkes Conductor server from your browser, create an access
key for your application, and save it as a CLI profile. No key or
secret is typed, pasted or printed.

The CLI opens the server's /cli/approve page and listens on 127.0.0.1 for its
answer. After you click Approve, the page finds or creates your application
(--name, default "default_app") and hands a new access key to the CLI, which
checks it and saves ~/.conductor-cli/config-<profile>.yaml.

Before opening anything it checks the server:
  - open-source Conductor needs no key: "create-api-key failed (oss_server)"
  - no CLI_APPROVAL in <server>/context.js: "create-api-key failed (no_approval_page)"

In that case, or when the browser runs on another computer (SSH, a container),
create a key under Access Control -> Applications and run 'conductor config save'.

Without --server it asks, defaulting to Developer Edition
(https://developer.orkescloud.com). The profile defaults to "developer" there,
else the host's first label (acme for acme.orkesconductor.com).`,
	Example: `  # Developer Edition, application "default_app" (the default --name)
  conductor auth create-api-key --name default_app

  # Another server, saved as profile "acme"
  conductor auth create-api-key --server https://acme.orkesconductor.com --name default_app

  # Name the application and the profile yourself, then use it
  conductor auth create-api-key --server https://acme.orkesconductor.com --name billing-agent --profile prod
  conductor --profile prod workflow list`,
	Args: cobra.NoArgs,
	// Failures are one "create-api-key failed (<code>): …" line; usage would bury it.
	SilenceUsage: true,
	RunE:         runCreateAPIKey,
}

const defaultAppName = "default_app"

// appNamePattern keeps the name safe in a URL and readable in the UI.
var appNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,63}$`)

func validAppName(name string) bool { return appNamePattern.MatchString(name) }

// applicationLine names the application create-api-key will use, printed on every
// run before the browser opens. The --name hint is shown only when the user
// didn't pick a name.
func applicationLine(name string, chosen bool) string {
	if chosen {
		return fmt.Sprintf("Application: %s (reuses yours, or creates it)", name)
	}
	return fmt.Sprintf("Application: %s (reuses yours, or creates it; use --name <app> for another)", name)
}

// loginTarget is a server resolved from user input: the API base the profile
// stores and the UI origin the browser opens.
type loginTarget struct {
	APIURL   string
	UIOrigin string
	Host     string
}

// resolveLoginTarget accepts a root URL, a UI URL or an API URL. A path ending
// in /api is kept as the API base (servers mounted under a prefix); any other
// path, such as a UI page pasted from the address bar, is dropped and the API
// base is <origin>/api.
//
// The origin is normalized the way browsers send it in the Origin header
// (lowercase host, no default port), because the callback compares the two
// exactly.
func resolveLoginTarget(raw string) (loginTarget, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := neturl.Parse(raw)
	if err != nil || u.Host == "" {
		return loginTarget{}, fmt.Errorf("invalid server URL %q", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return loginTarget{}, fmt.Errorf("server URL must be http or https: %q", raw)
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return loginTarget{}, fmt.Errorf("invalid server URL %q", raw)
	}
	origin := scheme + "://" + originHost(scheme, host, u.Port())
	api := origin + "/api"
	if path := strings.TrimRight(u.Path, "/"); strings.HasSuffix(path, "/api") {
		api = origin + path
	}
	return loginTarget{APIURL: api, UIOrigin: origin, Host: host}, nil
}

// originHost is host[:port] as a browser's Origin header has it: IPv6
// literals in brackets, and no port when it's the scheme's default.
func originHost(scheme, host, port string) string {
	defaultPort := (scheme == "https" && port == "443") || (scheme == "http" && port == "80")
	if port != "" && !defaultPort {
		return net.JoinHostPort(host, port)
	}
	if strings.Contains(host, ":") {
		return "[" + host + "]" // IPv6 literal
	}
	return host
}

// defaultLoginProfile names the profile after the server: "developer" for
// Developer Edition, else the first label of the host.
func defaultLoginProfile(host string) string {
	if host == "developer.orkescloud.com" {
		return "developer"
	}
	label, _, _ := strings.Cut(host, ".")
	if label == "" || label == "localhost" || net.ParseIP(host) != nil {
		return "local"
	}
	return label
}

func newLoginState() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// createAPIKeyError is how every create-api-key failure is reported: one stable first
// line, "create-api-key failed (<code>): <detail>", optionally followed by hint
// lines. Skills and agents match on the code.
type createAPIKeyError struct {
	Code   string
	Detail string
	Hint   string
}

func (e *createAPIKeyError) Error() string {
	s := fmt.Sprintf("create-api-key failed (%s): %s", e.Code, e.Detail)
	if e.Hint != "" {
		s += "\n" + e.Hint
	}
	return s
}

// createAPIKeyErrorHandler prints a create-api-key failure as plain text, so its first line is exactly
// "Error: create-api-key failed (<code>): <detail>" whether or not stderr is a terminal. Every other
// error goes to Fang's default handler unchanged.
func createAPIKeyErrorHandler(w io.Writer, styles fang.Styles, err error) {
	var appErr *createAPIKeyError
	if errors.As(err, &appErr) {
		_, _ = fmt.Fprintln(w, "Error: "+appErr.Error())
		return
	}
	fang.DefaultErrorHandler(w, styles, err)
}

func createAPIKeyFail(code, format string, a ...any) error {
	return &createAPIKeyError{Code: code, Detail: fmt.Sprintf(format, a...)}
}

// oneLine flattens text from the browser or a server so it can't break the
// single error line, and caps its length.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// loginOutcome is what the CLI tells the browser after it has checked and
// saved the key. The callback holds its response open until it arrives.
// result and profile are for conductor-ui's result page (see sendOutcome);
// status, title and body for the CLI's own page.
type loginOutcome struct {
	status      int
	result      string
	profile     string
	title, body string
}

// The result codes conductor-ui's /cli/approve?result=<code> page shows.
const (
	resultConnected       = "connected"
	resultNotConnected    = "not_connected"
	resultCheckTerminal   = "check_terminal"
	resultCancelled       = "cancelled"
	resultFailed          = "failed"
	resultExpired         = "expired"
	resultAlreadyAnswered = "already_answered"
)

// loginResult is what the browser hands back: a key, or an error code such as
// "denied" (with an optional description).
type loginResult struct {
	KeyID     string
	Secret    string
	AppName   string
	Err       string
	ErrDetail string
	reply     chan loginOutcome
}

// finish answers the browser's waiting request. It never blocks: the request
// may already have given up.
func (r loginResult) finish(o loginOutcome) {
	if r.reply == nil {
		return
	}
	select {
	case r.reply <- o:
	default:
	}
}

// loginReplyWait bounds how long the browser's request is held open while the
// CLI checks the key. Past it the page says to look at the terminal.
var loginReplyWait = 45 * time.Second

// loginCallback accepts exactly one POST carrying the expected state.
// Origin is not trusted: an https page posting to http://127.0.0.1 is a
// downgrade, so browsers send "Origin: null" under strict-origin referrer
// policies. Only a present, non-null, different origin is rejected.
//
// A wrong state is answered 403 and otherwise ignored, so an unrelated page
// can't end the wait; it is counted and named if the wait times out.
type loginCallback struct {
	state, uiOrigin string
	results         chan loginResult
	replyWait       time.Duration

	mu         sync.Mutex
	delivered  bool
	wrongState int
}

func loginCallbackHandler(state, uiOrigin string) *loginCallback {
	return &loginCallback{state: state, uiOrigin: uiOrigin, results: make(chan loginResult, 1), replyWait: loginReplyWait}
}

func (c *loginCallback) wrongStateCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wrongState
}

// claim marks the one delivery. Only the first caller gets true.
func (c *loginCallback) claim() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.delivered {
		return false
	}
	c.delivered = true
	return true
}

// deliver hands res to the CLI without blocking; the channel has room for the
// one delivery claim() allows.
func (c *loginCallback) deliver(res loginResult) bool {
	select {
	case c.results <- res:
		return true
	default:
		return false
	}
}

// sendOutcome answers a callback that carried the right state. A page that
// posted return=1 is sent back to its own /cli/approve?result=<code>, so
// conductor-ui shows the result in its own styling. Only codes go in that URL:
// never the key, and never text from the browser. Pages that don't ask (older
// conductor-ui) get the CLI's plain page.
func (c *loginCallback) sendOutcome(w http.ResponseWriter, r *http.Request, o loginOutcome, reason string) {
	if r.PostForm.Get("return") != "1" {
		writeLoginPage(w, o.status, o.title, o.body)
		return
	}
	q := neturl.Values{"result": {o.result}}
	if o.profile != "" {
		q.Set("profile", o.profile)
	}
	if reason != "" {
		q.Set("reason", reason)
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, c.uiOrigin+loginApprovePath+"?"+q.Encode(), http.StatusSeeOther)
}

func (c *loginCallback) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !c.acceptRequest(w, r) {
		return
	}
	if !c.claim() {
		c.sendOutcome(w, r, loginOutcome{status: http.StatusConflict, result: resultAlreadyAnswered,
			title: "Already answered", body: "The CLI already got an answer from this page. Check your terminal."}, "")
		return
	}
	if e := r.PostForm.Get("error"); e != "" {
		c.answerBrowserError(w, r, e)
		return
	}
	c.answerKey(w, r)
}

// acceptRequest answers and returns false for anything but a POST to the
// callback path, from no or the expected origin, carrying the right state.
// On true, r.PostForm is parsed.
func (c *loginCallback) acceptRequest(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != loginCallbackPath {
		writeLoginPage(w, http.StatusNotFound, "Not found", "")
		return false
	}
	if r.Method != http.MethodPost {
		writeLoginPage(w, http.StatusMethodNotAllowed, "Method not allowed", "")
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "null" && origin != c.uiOrigin {
		writeLoginPage(w, http.StatusForbidden, "Wrong origin", "This request did not come from "+c.uiOrigin+".")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, loginMaxBody)
	if err := r.ParseForm(); err != nil {
		writeLoginPage(w, http.StatusBadRequest, "Bad request", "")
		return false
	}
	got := r.PostForm.Get("state")
	if subtle.ConstantTimeCompare([]byte(got), []byte(c.state)) != 1 {
		c.mu.Lock()
		c.wrongState++
		c.mu.Unlock()
		writeLoginPage(w, http.StatusForbidden, "Wrong sign-in link", "This link was not opened by this CLI. Run conductor auth create-api-key again.")
		return false
	}
	return true
}

// answerBrowserError hands the page's error code e to the CLI and tells the
// page it wasn't connected.
func (c *loginCallback) answerBrowserError(w http.ResponseWriter, r *http.Request, e string) {
	c.deliver(loginResult{Err: oneLine(e), ErrDetail: oneLine(r.PostForm.Get("error_description"))})
	if isDenied(e) {
		c.sendOutcome(w, r, loginOutcome{status: http.StatusOK, result: resultCancelled,
			title: "Cancelled", body: "The CLI did not get access. You can close this tab."}, "")
		return
	}
	// Only a code the CLI knows goes back in the URL.
	reason := ""
	if _, ok := approvalSteps[e]; ok {
		reason = e
	}
	c.sendOutcome(w, r, loginOutcome{status: http.StatusOK, result: resultFailed,
		title: "Not connected", body: "The CLI was told the key could not be created. Check your terminal."}, reason)
}

// answerKey hands the posted key to the CLI and holds the response until the
// CLI has checked and saved it, so the page never says "connected" for a key
// the server rejected.
func (c *loginCallback) answerKey(w http.ResponseWriter, r *http.Request) {
	res := loginResult{
		KeyID:   r.PostForm.Get("keyId"),
		Secret:  r.PostForm.Get("secret"),
		AppName: r.PostForm.Get("appName"),
	}
	if res.KeyID == "" || res.Secret == "" {
		c.deliver(loginResult{Err: "missing_key"})
		c.sendOutcome(w, r, loginOutcome{status: http.StatusBadRequest, result: resultFailed,
			title: "Missing key", body: "The page sent no key. The CLI stopped; check your terminal."}, "")
		return
	}
	reply := make(chan loginOutcome, 1)
	res.reply = reply
	if !c.deliver(res) {
		c.sendOutcome(w, r, loginOutcome{status: http.StatusServiceUnavailable, result: resultExpired,
			title: "Not delivered", body: "The CLI is no longer waiting. Check your terminal."}, "")
		return
	}
	select {
	case o := <-reply:
		c.sendOutcome(w, r, o, "")
	case <-time.After(c.replyWait):
		c.sendOutcome(w, r, loginOutcome{status: http.StatusAccepted, result: resultCheckTerminal,
			title: "Check your terminal", body: "The CLI got the key and is still checking it. Your terminal shows the result."}, "")
	case <-r.Context().Done():
	}
}

func writeLoginPage(w http.ResponseWriter, status int, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>%s</title>
<body style="font:16px system-ui;max-width:520px;margin:15vh auto;padding:0 16px">
<h2>%s</h2><p>%s</p></body>`, html.EscapeString(title), html.EscapeString(title), html.EscapeString(body))
}

// isDenied reports whether the page's error means the user clicked Deny.
// "denied" is what the Launch Pad prototype sent.
func isDenied(code string) bool { return code == "access_denied" || code == "denied" }

// approvalSteps explains the error codes the approval page sends when a step
// fails. They are reported as approval_failed with the page's code quoted, so
// the code stays matchable and the user gets a sentence.
var approvalSteps = map[string]string{
	"app_create_failed":          "your account couldn't create the application; ask an admin, or use an existing key",
	"role_assign_failed":         "your account couldn't add roles to the application; ask an admin, or use an existing key",
	"key_create_failed":          "the server didn't create an access key for the application",
	"access_management_disabled": "access management (applications and access keys) is turned off on this server; ask an admin",
	"unauthorized":               "the browser session isn't signed in or has expired; sign in and run 'conductor auth create-api-key' again",
}

// browserError turns an error the page posted into the CLI's failure.
func browserError(res loginResult) error {
	switch {
	case isDenied(res.Err):
		return createAPIKeyFail("denied", "access was denied in the browser")
	case res.Err == "missing_key":
		return createAPIKeyFail("missing_key", "the browser answered without a key")
	}
	detail := "the browser reported " + strconv.Quote(res.Err)
	if why, ok := approvalSteps[res.Err]; ok {
		detail += " (" + why + ")"
	}
	if res.ErrDetail != "" {
		detail += ": " + res.ErrDetail
	}
	return createAPIKeyFail("approval_failed", "%s", detail)
}

// checkLoginKey exchanges the key for a token at <api>/token. A var so tests
// can stand in for the server.
var checkLoginKey = func(apiURL, keyID, secret string) (err error) {
	// The SDK panics decoding a 2xx text/plain body (reflect SetString on a
	// struct), e.g. when --server points at something that isn't the API.
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("unexpected response from %s/token", apiURL)
		}
	}()
	token, _, err := authentication.GetToken(
		*settings.NewAuthenticationSettings(keyID, secret),
		settings.NewHttpSettings(apiURL),
		&http.Client{Timeout: 30 * time.Second},
	)
	if err != nil {
		return err
	}
	if token.Token == "" {
		return fmt.Errorf("%s/token returned no token", apiURL)
	}
	return nil
}

// saveVerifiedProfile checks the key first and only then replaces the profile,
// atomically (temp file in the same directory, 0600, renamed over it). On any
// failure an existing profile is left exactly as it was.
func saveVerifiedProfile(dir, profileName, apiURL, keyID, keySecret string) (string, error) {
	path := cliconfig.Resolve(dir, profileName)
	kept := "no profile was saved"
	if _, err := os.Stat(path); err == nil {
		kept = fmt.Sprintf("the existing profile %q was kept unchanged", profileName)
	}
	if err := checkLoginKey(apiURL, keyID, keySecret); err != nil {
		return "", createAPIKeyFail("key_rejected", "the server rejected the new key %s at %s/token: %s; %s",
			keyID, apiURL, oneLine(err.Error()), kept)
	}
	if err := writeProfileAtomic(dir, path, map[string]string{
		"server":      apiURL,
		"server-type": "Enterprise",
		"auth-key":    keyID,
		"auth-secret": keySecret,
	}); err != nil {
		return "", createAPIKeyFail("save_failed", "could not write %s: %s; %s", path, oneLine(err.Error()), kept)
	}
	return path, nil
}

func writeProfileAtomic(dir, path string, values map[string]string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := yaml.Marshal(values)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".create-api-key-*.yaml")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // no-op once renamed
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// openBrowser and loginListen are vars so tests can see whether create-api-key
// got as far as opening a browser or a listener.
var openBrowser = func(target string) error {
	var c *exec.Cmd
	// target is the approval URL the CLI built itself; it's passed as an
	// argument, never through a shell.
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("open", target) //nolint:gosec // see above
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", target) //nolint:gosec // see above
	default:
		c = exec.Command("xdg-open", target) //nolint:gosec // see above
	}
	return c.Start()
}

var loginListen = net.Listen

// noApprovalPageDetail is the stable detail of the no_approval_page failure.
const noApprovalPageDetail = "this Conductor server doesn't offer CLI sign-in; create an access key in Access Control → Applications"

// ossServerDetail is the stable detail of the oss_server failure.
const ossServerDetail = "this is open-source Conductor; it needs no access key"

// createAPIKeyCheckTimeout bounds each request create-api-key makes before opening a
// browser: the OSS probe and the context.js fetch.
var createAPIKeyCheckTimeout = 5 * time.Second

// ossProbePath does not exist on any server. Without credentials, OSS answers
// it 404 (it has no auth layer) and Orkes answers 401 or 403. The same probe
// as the conductor skill's server-info.
const ossProbePath = "/metadata/workflow/__conductor_cli_probe__"

// checkNotOSS fails with oss_server when the API answers without credentials.
// Any other answer, including no answer, leaves the decision to the
// context.js check.
func checkNotOSS(ctx context.Context, apiURL string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL+ossProbePath, nil)
	if err != nil {
		return nil //nolint:nilerr // No probe means no OSS verdict; the context.js check decides.
	}
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: createAPIKeyCheckTimeout}).Do(req)
	if err != nil {
		return nil //nolint:nilerr // No answer means no OSS verdict; the context.js check decides.
	}
	_ = resp.Body.Close()
	// An HTML answer is a UI or a proxy, not the Conductor API: it says
	// nothing about OSS, so leave the decision to the context.js check.
	if strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
		return nil
	}
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent, http.StatusNotFound:
		return &createAPIKeyError{Code: "oss_server", Detail: ossServerDetail, Hint: fmt.Sprintf(
			"Use it without auth, e.g.\n  conductor --server %s workflow list", apiURL)}
	}
	return nil
}

// cliApprovalPattern finds the CLI_APPROVAL setting in context.js, which is
// JavaScript, not JSON: the key may be quoted or bare, the value a boolean or
// a string.
var cliApprovalPattern = regexp.MustCompile(`(?:^|[^\w$])["']?CLI_APPROVAL["']?\s*:\s*["']?([\w$]*)`)

// checkCLIApproval reads <UI origin>/context.js and fails with
// no_approval_page unless CLI_APPROVAL is true. Without it the UI has no
// /cli/approve page (or an admin switched it off), and the browser would land
// on a page that can't answer. There is deliberately no override. When the
// setting couldn't be read, the reason goes on a second line so the first
// line stays the same.
func checkCLIApproval(ctx context.Context, uiOrigin string) error {
	unconfirmed := func(format string, a ...any) error {
		return &createAPIKeyError{Code: "no_approval_page", Detail: noApprovalPageDetail,
			Hint: "Couldn't confirm CLI sign-in: " + oneLine(fmt.Sprintf(format, a...))}
	}
	contextURL := uiOrigin + "/context.js"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, contextURL, nil)
	if err != nil {
		return unconfirmed("could not read %s: %s", contextURL, err.Error())
	}
	resp, err := (&http.Client{Timeout: createAPIKeyCheckTimeout}).Do(req)
	if err != nil {
		return unconfirmed("could not read %s: %s", contextURL, err.Error())
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return unconfirmed("%s returned %s", contextURL, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return unconfirmed("could not read %s: %s", contextURL, err.Error())
	}
	m := cliApprovalPattern.FindSubmatch(body)
	if m == nil {
		return unconfirmed("%s has no CLI_APPROVAL setting", contextURL)
	}
	if string(m[1]) != "true" {
		return createAPIKeyFail("no_approval_page", "%s", noApprovalPageDetail)
	}
	return nil
}

func stdinIsTerminal() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

func runCreateAPIKey(cmd *cobra.Command, _ []string) error {
	if !validAppName(apiKeyAppName) {
		return createAPIKeyFail("invalid_name", "invalid --name %q: use 1-64 letters, digits, spaces, _ . or -, starting with a letter or digit", apiKeyAppName)
	}
	target, err := resolveLoginTarget(serverInputFor(cmd))
	if err != nil {
		return createAPIKeyFail("invalid_server", "%s", err.Error())
	}
	// Before any prompt, listener or browser: OSS needs no key, and only a
	// server whose UI offers CLI sign-in can approve one.
	if err = checkNotOSS(cmd.Context(), target.APIURL); err != nil {
		return err
	}
	if err = checkCLIApproval(cmd.Context(), target.UIOrigin); err != nil {
		return err
	}

	profileName := profile
	if !cmd.Flags().Changed("profile") {
		profileName = defaultLoginProfile(target.Host)
	}
	dir, err := cliconfig.Dir()
	if err != nil {
		return createAPIKeyFail("save_failed", "%s", err.Error())
	}
	if err = confirmProfileReplace(dir, profileName); err != nil {
		return err
	}

	state, err := newLoginState()
	if err != nil {
		return createAPIKeyFail("listen_failed", "%s", err.Error())
	}
	ln, err := loginListen("tcp", "127.0.0.1:0")
	if err != nil {
		return createAPIKeyFail("listen_failed", "could not listen on 127.0.0.1: %s", err.Error())
	}
	port := ln.Addr().(*net.TCPAddr).Port

	callback := loginCallbackHandler(state, target.UIOrigin)
	srv := &http.Server{
		Handler:           callback,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { _ = srv.Serve(ln) }()
	defer shutdownLoginServer(srv)

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	q := neturl.Values{}
	q.Set("port", strconv.Itoa(port))
	q.Set("state", state)
	q.Set("app", apiKeyAppName)
	approveURL := target.UIOrigin + loginApprovePath + "?" + q.Encode()

	fmt.Printf("Creating an access key for application %q on %s (profile %q).\n", apiKeyAppName, target.UIOrigin, profileName)
	fmt.Println(applicationLine(apiKeyAppName, cmd.Flags().Changed("name")))
	showApprovalPage(approveURL)
	fmt.Println("Waiting for you to approve in the browser…")

	res, err := waitForApproval(ctx, callback, target, profileName)
	if err != nil {
		return err
	}

	path, err := saveVerifiedProfile(dir, profileName, target.APIURL, res.KeyID, res.Secret)
	if err != nil {
		res.finish(loginOutcome{status: http.StatusBadGateway, result: resultNotConnected, title: "Not connected",
			body: "The server rejected the new key or the CLI could not save it. Check your terminal."})
		return err
	}
	res.finish(loginOutcome{status: http.StatusOK, result: resultConnected, profile: profileName, title: "You're connected",
		body: "The Conductor CLI saved the key. You can close this tab and go back to your terminal."})

	app := res.AppName
	if app == "" {
		app = apiKeyAppName
	}
	fmt.Printf("✓ Logged in to %s as %s (key %s).\n", target.UIOrigin, app, res.KeyID)
	fmt.Printf("✓ Saved profile %q: %s\n", profileName, path)
	fmt.Printf("\nUse it:            conductor --profile %s workflow list\n", profileName)
	fmt.Println("Add another server: conductor auth create-api-key --server <url>")
	return nil
}

// serverInputFor is the server the user picked: --server, else what they type
// at the prompt, else Developer Edition. --server is the root's persistent
// flag; it's read directly so a profile or CONDUCTOR_SERVER_URL never stands
// in for an explicit choice.
func serverInputFor(cmd *cobra.Command) string {
	if cmd.Flags().Changed("server") {
		serverInput, _ := cmd.Flags().GetString("server")
		return serverInput
	}
	serverInput := ""
	if stdinIsTerminal() {
		fmt.Printf("Conductor server [%s] (Enter for Developer Edition, or paste your server URL): ", loginDefaultServer)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		serverInput = strings.TrimSpace(line)
	}
	if serverInput == "" {
		serverInput = loginDefaultServer
	}
	return serverInput
}

// confirmProfileReplace fails unless profileName is new, --yes was given, or
// the user agrees to replace it.
func confirmProfileReplace(dir, profileName string) error {
	if _, err := os.Stat(cliconfig.Resolve(dir, profileName)); err != nil || yes {
		return nil //nolint:nilerr // No profile file to replace.
	}
	if !stdinIsTerminal() {
		return createAPIKeyFail("profile_exists", "profile %q already exists; pass --yes to replace it or --profile to pick another name", profileName)
	}
	if !confirm(fmt.Sprintf("Profile %q already exists. Replace it?", profileName)) {
		return createAPIKeyFail("cancelled", "kept the existing profile %q", profileName)
	}
	return nil
}

// showApprovalPage opens approveURL in the browser, or prints it.
func showApprovalPage(approveURL string) {
	if loginNoBrowser {
		fmt.Printf("Open this link in a browser on this computer:\n  %s\n", approveURL)
		return
	}
	if err := openBrowser(approveURL); err != nil {
		fmt.Printf("Could not open a browser (%v).\n", err)
		fmt.Printf("If your browser didn't open, visit:\n  %s\n", approveURL)
		return
	}
	// Stable line: skills relay "click Approve" only after seeing it.
	fmt.Printf("Opening %s — sign in and click Approve\n", approveURL)
}

// waitForApproval waits for the browser's answer, the timeout or an interrupt.
// A key comes back as a result; anything else as the create-api-key failure.
func waitForApproval(ctx context.Context, callback *loginCallback, target loginTarget, profileName string) (loginResult, error) {
	var res loginResult
	select {
	case res = <-callback.results:
	case <-time.After(loginTimeout):
		detail := fmt.Sprintf("no answer from the browser after %s", loginTimeout)
		if n := callback.wrongStateCount(); n > 0 {
			detail += fmt.Sprintf(" (%d callback(s) with the wrong state were ignored)", n)
		}
		return res, &createAPIKeyError{Code: "timeout", Detail: detail, Hint: fmt.Sprintf(
			"Is the browser on another computer, or did the page say CLI sign-in isn't enabled?\n"+
				"Create an access key in Access Control → Applications on %s, then run\n"+
				"  conductor config save --profile %s\n"+
				"and enter %s, Enterprise, and the key id and secret",
			target.UIOrigin, profileName, target.APIURL)}
	case <-ctx.Done():
		return res, createAPIKeyFail("interrupted", "stopped before the browser answered")
	}
	if res.Err != "" {
		return res, browserError(res)
	}
	return res, nil
}

// shutdownLoginServer gives an in-flight reply a moment to reach the browser,
// then closes everything. It never waits longer than that.
func shutdownLoginServer(srv *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		_ = srv.Close()
	}
}

func init() {
	createAPIKeyCmd.Flags().StringVar(&apiKeyAppName, "name", defaultAppName, "application to create or reuse (letters, digits, space, _ . -)")
	createAPIKeyCmd.Flags().BoolVar(&loginNoBrowser, "no-browser", false, "print the link instead of opening a browser")
	createAPIKeyCmd.Flags().DurationVar(&loginTimeout, "timeout", 5*time.Minute, "how long to wait for approval in the browser")
	authCmd.AddCommand(createAPIKeyCmd)
	rootCmd.AddCommand(authCmd)
}
