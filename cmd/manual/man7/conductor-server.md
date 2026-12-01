% CONDUCTOR-SERVER 7 "2026-11-30" "Conductor CLI" "Conductor Manual"

# NAME

conductor-server - run a local OSS server for development

# START AND CONNECT

Install Java 25+ and make java available in PATH.

```
conductor server start
conductor server status
conductor --server http://localhost:8080/api workflow list
```

The CLI downloads and starts an OSS server in the background on port 8080. It
reuses the cached JAR on later starts. The API is at http://localhost:8080/api;
the UI is at http://localhost:8080.

# LOGS AND SHUTDOWN

```
conductor server logs
conductor server logs --follow
conductor server stop
```

Logs show the last 50 lines by default; --lines changes that count.
Server JARs, the PID file, logs, and state are stored under
~/.conductor-cli/server/.

# PORT AND FOREGROUND MODE

```
conductor server start --port 9090
conductor --server http://localhost:9090/api workflow list
```

Use --foreground to keep the Java process attached to the terminal and display
its output there:

```
conductor server start --foreground
```

Stop the managed server before starting another instance. The CLI tracks one
managed server at a time.

# VERSIONS AND UPDATES

The default version is latest. To pin a release, replace VERSION below with a
version available from the CLI's server download source:

```
conductor server start --version VERSION
```

Stop the server before updating. Update downloads a fresh JAR even when a cached
copy exists:

```
conductor server stop
conductor server update
conductor server start
```

For a pinned release, pass the same --version VERSION to update and start.

# ENTERPRISE SERVERS

Local server management supports OSS only. For Enterprise, connect to an existing
server using config save and choose Enterprise as the server type.
See **conductor-configuration(7)**.

# SEE ALSO

conductor-server-start(1), conductor-server-status(1), conductor-server-logs(1),
conductor-server-stop(1), conductor-server-update(1)
