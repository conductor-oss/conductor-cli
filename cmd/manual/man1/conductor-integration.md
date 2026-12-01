Discover and manage integrations (Enterprise only).

# CREATE FROM JSON

Supply a connection name and provider type through a JSON argument, --file, or
stdin. An omitted or empty category uses the registered provider category.
Run conductor integration type-config TYPE to inspect provider-specific fields.

Use $.env.VAR as the entire string value of a configuration field to read it
from the CLI environment. Other fields, including description, remain literal.

```
conductor integration create --file connection.json
```

# INTERACTIVE CREATION

Use --interactive (-i) to answer prompts. A bare create in a terminal with no
JSON argument or --file also prompts. Piped stdin continues to accept JSON.
Interactive mode requires a terminal.

The CLI asks for the provider type, connection name, and fields declared by the
provider. The connection name defaults to the type. It follows field dependencies
and offers menus for dropdown fields. Use --advanced to include optional fields.
PASSWORD and FILE fields use a hidden prompt or a local file; --set refuses them.
Use repeatable --set field=value arguments for non-secret values.

The --type, --name, --description, --set, --advanced, and --model flags also select
interactive mode. They cannot be combined with JSON or --file. Use
--interactive=false to disable automatic terminal prompting.

```
conductor integration create -i
conductor integration create -i --type anthropic --model claude-sonnet-4-6
conductor integration create -i --type aws_bedrock_anthropic --set connectionType=EXTERNAL_ROLE --set region=us-east-1
```

Prompts go to stderr. Stdout receives the JSON result, including models for AI
providers. When omitted in interactive mode, description defaults to the provider
name followed by (added with conductor integration create).

# AI MODELS

Interactive creation lists the models the provider's key offers. Choose models
from that list or supply repeatable --model arguments. Unavailable model IDs are
refused before models are added.

Use models to list registered models, or --available to list those offered by
the key. Use add-model to register models under an existing connection.

```
conductor integration models anthropic
conductor integration models anthropic --available
conductor integration add-model anthropic --model claude-sonnet-4-6
```
