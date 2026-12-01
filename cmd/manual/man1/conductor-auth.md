Get credentials for a Conductor server and save them as a CLI profile.
This command group is separate from api-gateway auth, which manages gateway
authentication configurations.

# BROWSER APPROVAL

Run auth create-api-key to sign in from your browser. The CLI opens the server's
/cli/approve page and listens on 127.0.0.1 for the answer. After approval, the
page finds or creates your application and returns a new access key. The CLI
checks the key before saving it. No key or secret is typed, pasted, or printed.

The application defaults to default_app. Use --name to select another application.
Without --server, the CLI asks for a server and defaults to Developer Edition
(https://developer.orkescloud.com). The profile defaults to developer there;
elsewhere it defaults to the host's first label, such as acme for
acme.orkesconductor.com. Use --profile to choose a different profile.

```
conductor auth create-api-key --name default_app
conductor auth create-api-key --server https://acme.orkesconductor.com --name default_app
conductor auth create-api-key --server https://acme.orkesconductor.com --name billing-agent --profile prod
conductor --profile prod workflow list
```

Named profiles are saved in ~/.conductor-cli/config-NAME.yaml. The default
profile uses config.yaml. An existing profile requires confirmation before
replacement; --yes skips that confirmation. A rejected key leaves it unchanged.

# SERVER REQUIREMENTS

Before opening a browser or listener, the CLI checks the server. OSS Conductor
needs no access key and returns the oss_server failure code. A server without
CLI_APPROVAL enabled in context.js returns no_approval_page.

If browser approval is unavailable, or the browser runs on another computer
(such as with SSH or a container), create a key under Access Control ->
Applications and run conductor config save to enter it.

Use --no-browser to print the approval link instead of opening it automatically.
The browser must still be able to reach the CLI's local callback listener.
The default approval timeout is five minutes; --timeout changes it.

Failures start with Error: create-api-key failed (code): followed by details.
Additional lines can provide recovery instructions.
