Run polling task workers from local programs, JavaScript files, or a remote
registry. Start with **conductor-workers(7)** for a working stdio example.

# STDIO WORKERS

Poll tasks and start one invocation of a local program per task. Put CLI flags
before -- and program arguments after it. The program reads the full task JSON
from stdin and writes one result JSON object to stdout. Write diagnostics to
stderr. See **conductor-workers(7)** for a complete Python example.

## RESULT FORMAT

A successful result can include output and task logs:

```
{
  "status": "COMPLETED",
  "output": {"greeting": "Hello, Ada"},
  "logs": ["Greeting generated"]
}
```

The stdio adapter accepts COMPLETED, FAILED, and IN_PROGRESS. Use reason to explain
a failure. IN_PROGRESS leaves the task unfinished; further task updates are needed
to complete it. A zero process exit code means the JSON status is used. A nonzero
exit code, invalid JSON, or an unsupported status reports FAILED.

FAILED_WITH_TERMINAL_ERROR is not accepted. A FAILED result remains subject to the
task definition's retry policy.

## CONCURRENCY, TIMEOUTS, AND SHUTDOWN

--count sets the maximum tasks requested per batch, default 1. Tasks in a batch run
concurrently; the next poll waits for the whole batch to finish.

```
conductor worker stdio --type greet_task --count 5 \
  --exec-timeout 60 -- python3 worker.py
conductor worker stdio --type greet_task -- ./worker.sh --verbose
```

Put CLI flags before -- and worker arguments after it. --poll-timeout is the server
poll timeout in milliseconds, default 100. --exec-timeout limits each stdio program
in seconds; 0, the default, sets no execution limit. These are separate from the
server's task timeout and retry settings.

The first interrupt stops polling and lets the current batch finish. A second
interrupt exits immediately.

## WORKER ENVIRONMENT

Each stdio invocation receives:

* TASK_TYPE: task type.
* TASK_ID: task ID.
* WORKFLOW_ID and EXECUTION_ID: the same workflow execution ID.
* POLL_DOMAIN: supplied when --domain is set.

When configured, the CLI also passes CONDUCTOR_SERVER_URL,
CONDUCTOR_ACCESS_KEY_ID, CONDUCTOR_ACCESS_KEY_SECRET, and CONDUCTOR_AUTH_TOKEN.
The child otherwise inherits the CLI process environment.

# JAVASCRIPT WORKERS

worker js is experimental. It runs a JavaScript file in the embedded JavaScript
engine, not an external Node.js process:

```
conductor worker js --type greet_task worker.js
```

Its result contract differs from stdio: scripts can return status and body, with
body becoming task output.

# REMOTE WORKERS

Run a worker from the remote registry (experimental, Enterprise only).
Requires the worker-code registry.

```
conductor worker list-remote
conductor worker remote --type greet_task
```

Downloaded code is cached locally. --refresh downloads it again. The CLI supports
registry language labels NODEJS, executed in its embedded JavaScript engine, and
PYTHON, executed with python3. Remote Python workers default to a 100-second
execution limit; --exec-timeout changes it. JavaScript execution does not enforce
that limit.

```
conductor worker remote --type greet_task --count 5 --refresh
conductor worker remote --type greet_task \
  --worker-id worker-1 --domain prod
```

# LIST REMOTE WORKERS

List workers in the worker-code registry (experimental, Enterprise only).

Use --namespace to select a namespace:

```
conductor worker list-remote --namespace production
```

See **conductor-worker-remote(1)** to download and run a listed worker.
