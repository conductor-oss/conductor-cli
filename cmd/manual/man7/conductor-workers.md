% CONDUCTOR-WORKERS 7 "2026-11-30" "Conductor CLI" "Conductor Manual"

# NAME

conductor-workers - run task workers and return results

# RUN A STDIO WORKER

A stdio worker is a program that reads a task from stdin and writes one JSON result
to stdout. It works with OSS and Enterprise servers. Register the task definition
and use its name as --type:

```
conductor task create task.json
conductor worker stdio --type greet_task -- python3 worker.py
```

A minimal worker.py:

```
import json
import sys

task = json.load(sys.stdin)
name = task.get("inputData", {}).get("name", "world")
result = {
    "status": "COMPLETED",
    "output": {"greeting": "Hello, " + name},
}
json.dump(result, sys.stdout)
```

The CLI continuously polls and starts one program invocation per task. Stdin
contains the full task object, including inputData, taskId, and workflowInstanceId.
Write diagnostics to stderr so stdout remains a single JSON document.

# RUN THE WORKFLOW

Start a workflow whose definition contains a SIMPLE task named greet_task:

```
conductor workflow start --workflow greeting --input '{"name":"Ada"}'
```

The workflow must map its name input into the task's inputData. The polling worker
receives the task, runs the program, and reports its result to the server.

# ADJUST THE WORKER

Use --count to process more tasks in each batch and --exec-timeout to limit each
program invocation:

```
conductor worker stdio --type greet_task --count 5 \
  --exec-timeout 60 -- python3 worker.py
```

See **conductor-worker(1)** for result statuses, failure handling, timeouts,
shutdown, and environment variables.

# OTHER WORKER TYPES

**conductor-worker-js(1)** runs a local script in an embedded JavaScript engine.
**conductor-worker-list-remote(1)** and **conductor-worker-remote(1)** discover and
run code from a worker-code registry. These commands are experimental; registry
access is Enterprise only and requires the worker-code registry.

# SEE ALSO

conductor-task-create(1), conductor-workflow-start(1), conductor-worker-stdio(1),
conductor-worker-js(1), conductor-worker-remote(1), conductor-worker-list-remote(1)
