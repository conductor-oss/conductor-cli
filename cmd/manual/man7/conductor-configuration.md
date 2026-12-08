% CONDUCTOR-CONFIGURATION 7 "2026-11-30" "Conductor CLI" "Conductor Manual"

# NAME

conductor-configuration - connect to Conductor and manage profiles

# CONNECT TO A SERVER

Save a connection interactively, then check it:

```
conductor config save
conductor config show
conductor workflow list
```

Leave the profile name empty to save the default connection. Enter the server URL,
including any deployment path before /api. The CLI appends /api when it is absent.
Set the server type to `Enterprise`.
Press Enter to retain an existing setting.

A local development server normally needs no credentials:

```
conductor --server http://localhost:8080/api workflow list
```

The save command offers an application key and secret or an
authentication token. Key credentials are exchanged for a JWT and the CLI caches
that token. A directly supplied auth token takes precedence over key credentials.

For an Orkes server with CLI approval enabled, auth create-api-key obtains an
application key through the browser and saves a profile without copying secrets:

```
conductor auth create-api-key --server https://acme.orkesconductor.com --profile production
conductor --profile production workflow list
```

See conductor-auth(1) for browser requirements and manual setup alternatives.

# NAMED PROFILES

Use profiles to keep development and production connections separate:

```
conductor config save --profile production
conductor --profile production workflow list
conductor --profile production config show
conductor config list
```

The default file is ~/.conductor-cli/config.yaml. Named profiles use
~/.conductor-cli/config-NAME.yaml. A named profile must exist before use, except
when creating it with config save or auth create-api-key.
--profile default selects the default profile;
it skips the profile-name prompt when saving but still prompts for settings.

# ENVIRONMENT SETTINGS

For unattended use, set the connection variables needed by the command:

* CONDUCTOR_SERVER_URL: server URL.
* CONDUCTOR_SERVER_TYPE: set to `Enterprise`.
* CONDUCTOR_AUTH_KEY and CONDUCTOR_AUTH_SECRET: application key credentials.
* CONDUCTOR_AUTH_TOKEN: an authentication token, as an alternative to key credentials.
* CONDUCTOR_PROFILE: select a saved profile instead.

For an authenticated connection:

```
export CONDUCTOR_SERVER_URL=https://conductor.example.com/api
export CONDUCTOR_SERVER_TYPE=Enterprise
export CONDUCTOR_AUTH_TOKEN=your-token
conductor workflow list
```

# SOURCE PRECEDENCE

Flags override individual connection settings. All remaining settings come from
one source; files and environment settings are not merged:

1. --config PATH selects that file.
2. Otherwise, a non-default --profile NAME or CONDUCTOR_PROFILE selects its file.
3. Otherwise, any nonempty connection environment variable selects the environment.
4. Otherwise, the CLI reads ~/.conductor-cli/config.yaml.

--profile takes precedence over CONDUCTOR_PROFILE. The value default aliases
config.yaml; it does not prevent connection environment variables from taking
precedence. An explicitly selected file ignores those environment settings.

Without a server URL, the CLI probes the managed local server's port and then
8080. If neither responds, an interactive terminal can offer to start a server;
an unattended invocation reports an error.

# INSPECT AND DELETE

config show reports each setting's source and masks secrets unless --show-secrets
is supplied. Use --json for structured output.

```
conductor config show --json
conductor config delete production
conductor config delete production --yes
```

Deletion accepts a profile name as an argument or with --profile. The name default
refers to config.yaml. Deleting a profile removes the local file; it does not
revoke credentials on the server.

# SEE ALSO

conductor(1), conductor-auth(1), conductor-config-save(1), conductor-config-show(1), conductor-config-delete(1)
