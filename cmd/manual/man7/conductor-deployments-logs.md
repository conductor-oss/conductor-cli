% "CONDUCTOR-DEPLOYMENTS-LOGS" "7" "2026-11-06" "Conductor CLI" "Conductor Manual"

# NAME

conductor-deployments-logs \- read sandbox application logs

# DESCRIPTION

These commands are experimental. Supply **--foundry-url URL** or **FOUNDRY_URL**.

**conductor deployments logs** prints the retained application logs of one sandbox and exits.
**--follow** prints retained logs, then keeps reading new records until
interrupted. **log** is an alias for **logs**. Records from all replicas arrive
in one stream.

```sh
conductor deployments logs --name demo --tail 100
conductor deployments logs --name demo --tail 0 --follow
conductor deployments logs --name demo --since 1h --timestamps --timezone utc
conductor deployments logs --name demo --json
```

# HISTORY

**--tail** and **--follow** work like **tail(1)**. **--tail** counts records
across all replicas. **--tail 0 --follow** prints only new records.

**--since** selects history before **--tail** is applied. Foundry resolves
durations such as **--since 2m** when the stream opens. **--since** does not
limit live records. Use **--tail** or **--since** to stay within the server's
history budgets.

# OUTPUT

Log records go to stdout. CLI warnings and errors go to stderr. Default output
streams records into one bordered table with fixed column widths and a single
header. **--json** emits JSONL, one object per record. **--csv** emits one header, then one row per record. **--format** evaluates a Go template
once per record; table templates are not supported. **--timestamps** adds an
event time column in **--timezone**, rounded to milliseconds with three decimal places. Use **--format '{{.message}}'** for
plain message output.

Structured output retains **timestamp** and optional **observedAt**.
**observedAt** is the collection time, not the Loki receipt time. Clocks need
not be synchronized. **source.id** identifies interleaved sources; there is no
per-replica selection.

# LIMITS

Encoded records larger than 2 MiB are rejected by the CLI. Streams do not
reconnect. Credential expiry ends the stream; run the command again.
**--request-timeout** bounds response headers, not the lifetime of the stream.

# EXIT STATUS

Ctrl-C stops a follow with exit status 130. A closed stdout pipe exits
successfully. See **conductor-deployments-configuration(7)** for other exit statuses.

# SEE ALSO

**conductor-deployments-logs(1)**, **conductor-deployments-configuration(7)**, **tail(1)**
