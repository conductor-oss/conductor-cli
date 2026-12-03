Generate shell completion scripts on stdout. See each shell's help for installation.
Repeat installation after upgrading the CLI.

# BASH

Generate Bash completion. Install and load bash-completion first.

Current session:

```
source <(conductor completion bash)
```

Future sessions:

```
mkdir -p "$HOME/.local/share/bash-completion/completions"
conductor completion bash > \
  "$HOME/.local/share/bash-completion/completions/conductor"
```

If this directory is not loaded automatically, add the following after loading
bash-completion in ~/.bashrc (or ~/.bash_profile on macOS):

```
source "$HOME/.local/share/bash-completion/completions/conductor"
```

# ZSH

Generate Zsh completion.

Current session:

```
autoload -Uz compinit
compinit
source <(conductor completion zsh)
```

Future sessions:

```
mkdir -p "$HOME/.zsh/completions"
conductor completion zsh > "$HOME/.zsh/completions/_conductor"
```

Add these lines to ${ZDOTDIR:-$HOME}/.zshrc, placing fpath before any existing
compinit call, then start a new shell:

```
fpath=("$HOME/.zsh/completions" $fpath)
autoload -Uz compinit
compinit
```

# FISH

Generate Fish completion.

Current session:

```
conductor completion fish | source
```

Future sessions (run in Fish):

```
mkdir -p "$__fish_config_dir/completions"
conductor completion fish > "$__fish_config_dir/completions/conductor.fish"
```

Start a new shell to load the saved script.

# POWERSHELL

Generate PowerShell completion.

Current session:

```
conductor completion powershell | Out-String | Invoke-Expression
```

For future sessions, add that line to your PowerShell profile ($PROFILE).
