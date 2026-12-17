% "CONDUCTOR-DEPLOYMENTS-CONFIGURATION" "7" "2026-11-30" "Conductor CLI" "Conductor Manual"

# NAME

conductor-deployments-configuration \- experimental Foundry configuration

# DESCRIPTION

Foundry commands are experimental:

```sh
conductor deployments --foundry-url https://foundry.example.com list
```

The endpoint must be supplied through **--foundry-url** or **FOUNDRY_URL**.
There is no built-in endpoint. Foundry does not use Conductor's **--server**.

# AUTHENTICATION

Use **conductor deployments login --token KEY**, or set **FOUNDRY_TOKEN**.
Login verifies access before saving the credential. **conductor deployments sso login**
uses browser authentication. **identity show** verifies the selected identity;
**identity list** lists locally saved sessions. **logout** removes a selected
session; **logout --all** removes all saved Foundry sessions.

**--key-id** or **FOUNDRY_KEY_ID** selects a saved identity. Sessions are private
YAML files under **~/.conductor-cli/foundry/sessions/**. An environment token
wins over saved sessions. Credentials are scoped to the supplied endpoint.

# YAML PROFILES

Foundry preferences share Conductor's **~/.conductor-cli/config.yaml**.
**--profile NAME** or **CONDUCTOR_PROFILE** selects **config-NAME.yaml**;
**default** selects **config.yaml**. **--config PATH** selects an explicit
YAML file. **FOUNDRY_CONFIG** is also supported; an explicit config path or named
Conductor profile takes precedence.

```yaml
server: http://localhost:8080/api
foundry:
  display:
    color: auto
    ascii: false
    timezone: local
```

Use **conductor deployments config set display.color never** to update a preference.
**config unset**, **config get**, **config list --show-origin**, and **config path**
inspect or change the selected file. Writes preserve other Conductor settings.
All configuration and session files use the **.yaml** extension.

# ENVIRONMENT

Explicit flags take precedence over environment values. Display preferences
fall back to the selected YAML file and then built-in defaults.

- **FOUNDRY_URL**: required Foundry endpoint.
- **FOUNDRY_TOKEN**, **FOUNDRY_KEY_ID**: authentication and session selection.
- **FOUNDRY_TARGET**, **FOUNDRY_WORKSPACE_ID**: workspace selection.
- **FOUNDRY_COLOR**, **FOUNDRY_ASCII**, **FOUNDRY_TIMEZONE**: display preferences.
- **FOUNDRY_PROGRESS**: **auto**, **plain**, **tty**, or **never**.
- **FOUNDRY_RETRY**: read and upload retry count; zero disables retries.
- **FOUNDRY_REQUEST_TIMEOUT**, **FOUNDRY_CONNECT_TIMEOUT**,
  **FOUNDRY_UPLOAD_IDLE_TIMEOUT**, **FOUNDRY_RUN_TIMEOUT**: durations with units.
- **NO_COLOR** and **NO_PROGRESS**: suppress color and progress respectively.

Use **-v** for debug logs on stderr. Results remain on stdout.

# OUTPUT

Default results and errors use tables, except **conductor deployments logs**,
**conductor deployments login**, and **conductor deployments sso login**,
which use plain text. Login prints URLs without table borders, and plain errors
omit code and trace ID fields.
**--json**, **--csv**, and **--format TEMPLATE** select structured output and
are mutually exclusive. **--no-headers** omits collection headers. **--quiet** and **--no-progress** suppress progress.

# EXIT STATUS

Foundry uses 0 for success, 1 for unexpected errors, 2 for invalid usage,
3 for not found, 4 for conflicts, 5 for authentication errors,
6 for unsupported operations, 7 for timeouts, 8 for remote failures,
and 130 for interruption. A closed output pipe exits successfully.
These exit codes apply to Foundry commands.

# SEE ALSO

**conductor-deployments(1)**, **conductor-deployments-login(1)**,
**conductor-configuration(7)**
