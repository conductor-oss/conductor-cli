% "CONDUCTOR-FOUNDRY-RUNTIME" "7" "2026-11-06" "Conductor CLI" "Conductor Manual"

# NAME

conductor-foundry-runtime \- change sandbox arguments and environment variables

# DESCRIPTION

These commands are experimental. Supply **--foundry-url URL** or **FOUNDRY_URL**.

**conductor foundry runtime apply** changes runtime overrides for one sandbox selected by
**--name** or **--identifier**. Support depends on the sandbox's runtime provider.
Use **conductor foundry config** for local CLI preferences.

Each supplied field replaces its entire customer override collection. Omitted
fields stay unchanged. Empty collections clear overrides and restore image
defaults. **--env** replaces all customer environment overrides, even when only
one variable is supplied; it does not merge individual variables.

# INPUT

Supply a JSON object with **args** (an array of strings), **env** (an object of
strings), or both. Null values and unknown fields are rejected. **--file -**
reads stdin. File input cannot be combined with value flags.

```json
{
  "args": ["--queue", "orders"],
  "env": {"LOG_LEVEL": "debug", "QUEUE": "orders"}
}
```

```sh
conductor foundry runtime apply --name orders --file runtime.json
conductor foundry runtime apply --name orders --env LOG_LEVEL=debug --env QUEUE=orders
conductor foundry runtime apply --name orders --args-json '["--queue","orders"]'
conductor foundry runtime apply --name orders --clear-env
conductor foundry runtime apply --name orders --clear-args
```

Argument and environment flags can be combined in one request. Each collection
allows at most 256 entries; arguments, environment names, and values together
must fit within 64 KiB of UTF-8 without NUL characters. Environment names must
match `[A-Za-z_][A-Za-z0-9_]*`.

Foundry-managed **CONDUCTOR_SERVER_URL**, **CONDUCTOR_AUTH_KEY**, and
**CONDUCTOR_AUTH_SECRET** cannot be changed here. Values persist in Run history;
use this command for non-secret configuration. Diagnostic trace logs redact
arguments and environment fields; command output and stored Run history retain them.

# ROLLOUT

The command returns after acceptance by default. **--wait** waits for rollout.
**--run-timeout** limits monitoring. Failure or cancellation can leave the new
configuration applied. Interrupting local monitoring does not cancel the remote
Run. Inspect the returned Run ID with **conductor foundry runs get --run-id ID --json** to
see requested, resolved, and applied configuration and rollout status.

# SEE ALSO

**conductor-foundry-runtime-apply(1)**, **conductor-foundry-runs(1)**, **conductor-foundry-configuration(7)**,
**conductor-man(1)**
