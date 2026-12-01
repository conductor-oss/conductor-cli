Manage workflow definitions and their executions. Register a definition with
create, start a run with start, and inspect it with status or get-execution.
See **conductor(1)** for a complete setup and execution example.

# START EXECUTIONS

Start an execution of a registered workflow. Supply its name with --workflow;
the command prints the execution ID by default.

## INPUT AND VERSION

Use --input for a JSON object or --file to read input from a file. These options
are mutually exclusive. With neither, the workflow receives empty input.

```
conductor workflow start --workflow my_workflow --file input.json
```

Use --version to select a workflow definition version. The default, 0, selects
the latest version. --correlation attaches a correlation ID to the execution.

## SYNCHRONOUS EXECUTION

Use --sync to wait for the server's synchronous response and print its output.
Use --full to include the returned run details:

```
conductor workflow start --workflow my_workflow --sync --full
```

Available on OSS and Enterprise. The server limits the wait;
a response can arrive while the workflow is still running.
Inspect its status rather than treating the CLI's exit code as workflow success.
Use --wait-until TASK_REFERENCE to wait for a particular task reference instead.
