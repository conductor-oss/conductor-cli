Get application credentials for a Conductor server and save them as a CLI profile.
This command group is separate from api-gateway auth, which manages gateway
authentication configurations.

Use **conductor-auth-create-api-key(1)** for browser-approved key creation.
Read **conductor-authentication(7)** for the setup walkthrough, server requirements,
unattended use, credential replacement, and troubleshooting.

# COMMAND DEFAULTS

The application defaults to default_app. Use --name to select another application.
Without --server, the CLI prompts when interactive and otherwise uses Developer
Edition (https://developer.orkescloud.com). Existing connection settings do not
select the server for this command.

The profile defaults to developer for Developer Edition; otherwise it uses the
host's first label, or local for localhost and IP addresses. Use --profile to
choose a different profile. An existing profile requires confirmation before
replacement; --yes skips that confirmation.

Use --no-browser to print the approval link instead of opening it automatically.
The default approval timeout is five minutes; --timeout changes it.

# ERRORS

Failures start with Error: create-api-key failed (code): followed by details.
Additional lines can provide recovery instructions. See
**conductor-authentication(7)** for recovery by setup stage.
