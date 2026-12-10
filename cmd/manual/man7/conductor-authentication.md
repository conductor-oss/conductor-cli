% CONDUCTOR-AUTHENTICATION 7 "2026-12-09" "Conductor CLI" "Conductor Manual"

# NAME

conductor-authentication - set up, use, and replace CLI credentials

# CHOOSE A CONNECTION METHOD

For servers with CLI approval enabled, use auth create-api-key to obtain
an application access key through your browser. If approval is unavailable, save
an existing key or token with config save. For unattended jobs, supply existing
credentials through a profile or the environment.

See **conductor-auth-create-api-key(1)** for command options and
**conductor-configuration(7)** for configuration sources and precedence.

# CONNECT THROUGH YOUR BROWSER

Choose the server, application, and local profile explicitly to keep environments
separate:

```
conductor auth create-api-key --server https://acme.orkesconductor.com --name billing-agent --profile prod
conductor --profile prod config show
conductor --profile prod workflow list
```

The CLI pairs this session with your browser for a one-time approval. Sign in
and approve the request; the CLI then saves the application's credentials in
your profile for later commands.

Named profiles are saved in ~/.conductor-cli/config-NAME.yaml; --profile default
selects config.yaml. The new file contains the server URL, server type Enterprise,
key identifier, and secret. Keep it private. config show masks credentials by
default and reports where each setting came from.

Saving prod does not make it the default profile. Select it with --profile prod
on later commands, or set CONDUCTOR_PROFILE=prod. When creating another key,
always choose the intended server with --server: auth create-api-key does not
take its server from a saved profile or CONDUCTOR_SERVER_URL. Its --profile
selects the destination profile to write. See **conductor-auth(1)** for defaults.

# WHEN BROWSER APPROVAL IS UNAVAILABLE

Browser setup requires the server's /cli/approve page and CLI_APPROVAL enabled
in context.js. If the CLI cannot confirm that setting, it reports no_approval_page
before opening a browser or callback listener.

With --no-browser, the CLI prints the approval link for you to open manually.
The browser must still reach the CLI's callback listener on 127.0.0.1. This flag
does not turn approval into a remote or unattended sign-in flow. A browser on
your workstation cannot normally reach that listener in an SSH session or an
isolated container.

If approval is unavailable or the browser cannot reach the CLI, save an existing
key or token on the machine running the CLI. On servers with application access
management, keys are available under Access Control -> Applications in the UI:

```
conductor config save --profile prod
conductor --profile prod config show
conductor --profile prod workflow list
```

Enter the server API URL, choose server type Enterprise, and select key/secret
authentication. An existing authentication token is another supported option.
For a server deployed under a path prefix, include that prefix before /api.
Use the same API URL with --server when using browser approval.

# USE CREDENTIALS IN UNATTENDED JOBS

Create credentials before starting a CI job or worker. Browser approval requires
a person even when --yes skips replacement confirmation. Jobs can use a profile
provisioned on their machine, or connection variables injected by their secret
store. For environment-based key authentication, inject CONDUCTOR_AUTH_KEY and
CONDUCTOR_AUTH_SECRET, then run:

```
unset CONDUCTOR_PROFILE CONDUCTOR_AUTH_TOKEN
export CONDUCTOR_SERVER_URL=https://acme.orkesconductor.com/api
export CONDUCTOR_SERVER_TYPE=Enterprise
conductor workflow list
```

Do not add --profile or --config to this environment-based example: an explicitly
selected file takes precedence over connection environment variables. A supplied
auth token takes precedence over key credentials. To use token authentication
instead, inject CONDUCTOR_AUTH_TOKEN and omit the key pair.

Files and environment settings are not merged. Supply the full connection in
the selected source. See **conductor-configuration(7)** for the complete rules.

# REPLACE OR REMOVE ACCESS

To replace the credentials saved in prod, run auth create-api-key with the same
server, application, and profile, then confirm replacement. The application can
be reused, but the approval flow creates a new access key. The CLI validates the
new key before atomically replacing the profile. A rejected key or failed save
leaves an existing profile unchanged.

Verify the replacement with config show and an operation that the application
must be able to perform. Update any other jobs that use the old key before
revoking that key through the server's access management. Replacing a local
profile does not revoke its previous server key. If key creation succeeded but
local setup failed, check the application's keys on the server before retrying;
the CLI does not remove the newly created key on a local failure.

To remove the local profile:

```
conductor config delete prod
```

This deletes the local file only. Revocation is a separate server operation;
deleting the profile does not revoke the key or remove other copies of it.

# TROUBLESHOOT BY SETUP STAGE

Use the failure code in the terminal to identify the stage that failed:

* Before approval: no_approval_page means CLI approval is disabled or could not
  be confirmed; check the additional error details or use manual setup.
* In the browser: unauthorized means the browser session needs sign-in.
  app_create_failed or role_assign_failed requires help from an administrator
  or an existing key. These browser codes appear inside approval_failed errors.
* Waiting for approval: keep the CLI running and open the current link in a
  browser that can reach its listener. After a timeout, restart the command and
  use the new link. --timeout allows more time but does not fix connectivity.
* Validating or saving: key_rejected means the credential check failed; check the API
  URL and server response. save_failed means the profile could not be written;
  check the reported path and filesystem permissions. An existing profile is
  preserved in either case.
* After setup: inspect config show with the same profile and flags as the failing
  command. Check that the intended credentials are active, then check the
  application's permissions for that operation on the server. Creating another
  key is not a substitute for granting the needed access.

# SEE ALSO

conductor-auth(1), conductor-auth-create-api-key(1), conductor-config-save(1),
conductor-config-show(1), conductor-config-delete(1), conductor-configuration(7)
