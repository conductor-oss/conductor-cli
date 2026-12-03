Manage workflow definitions, executions, tasks, and workers on Conductor OSS or
Orkes Conductor. Commands use a saved connection, environment settings, or flags.

# QUICK START

For an existing server, save its connection settings and list workflows:

```
conductor config save
conductor workflow list
```

Choose OSS for an OSS server or Enterprise for Orkes Conductor. Enterprise
connections commonly use an application key and secret or an authentication token.
See **conductor-configuration(7)** for profiles and unattended use.

For local development, install Java 25+ and start an OSS server:

```
conductor server start
conductor --server http://localhost:8080/api workflow list
```

See **conductor-server(7)** for logs, ports, versions, and shutdown.

# RUN A WORKFLOW

Register an existing workflow definition, then start an execution with JSON input:

```
conductor workflow create workflow.json
conductor workflow start --workflow my_workflow --input '{"name":"Ada"}'
```

Replace my_workflow with the definition's name. The start command prints an
execution ID. Use that ID to inspect the run:

```
conductor workflow status WORKFLOW_ID
conductor workflow get-execution WORKFLOW_ID --complete
```

Workflow definitions describe tasks. Executions are individual runs of those
definitions. SIMPLE tasks need a polling worker; built-in task types are handled
by the server. See **conductor-workers(7)** for worker setup and
**conductor-schedules(7)** for recurring runs.

For synchronous execution, input files, and version selection, see
**conductor-workflow(1)**.

# FIND COMMANDS AND OPTIONS

```
conductor --help
conductor workflow --help
conductor workflow start --help
```

Command references use hyphenated names, for example
**conductor-workflow-start(1)**. Options inherited from the root command, including
--server and --profile, appear in each command's manual.

Some commands offer --json and --csv output. Use the flags listed in that command's
help; they are not global options. Use --yes to skip deletion confirmation.
