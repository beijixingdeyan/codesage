package main

import (
	"flag"
	"fmt"
	"os"
)

func cmdCompletion(args []string) int {
	fs := flag.NewFlagSet("completion", flag.ContinueOnError)
	_ = parseGlobal(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	shell := "bash"
	if fs.NArg() > 0 {
		shell = fs.Arg(0)
	}
	switch shell {
	case "bash":
		fmt.Print(bashCompletion)
	case "zsh":
		fmt.Print(zshCompletion)
	case "fish":
		fmt.Print(fishCompletion)
	default:
		fmt.Fprintf(os.Stderr, "codesage completion: unsupported shell %q (bash|zsh|fish)\n", shell)
		return 2
	}
	return 0
}

const bashCompletion = `# bash completion for codesage — source:  source <(codesage completion bash)
_codesage() {
    local cur prev subcommands
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"
    subcommands="index query graph watch serve export stats plugins config completion version help"

    if [ "$COMP_CWORD" -eq 1 ]; then
        COMPREPLY=( $(compgen -W "$subcommands" -- "$cur") )
        return 0
    fi
    case "${COMP_WORDS[1]}" in
        index|watch|serve)
            COMPREPLY=( $(compgen -d -- "$cur") )
            ;;
        query|graph)
            COMPREPLY=( $(compgen -W "--json --lang -n --depth --callers --callees --all --config -v --no-color" -- "$cur") )
            ;;
        export)
            COMPREPLY=( $(compgen -W "--format --out --lang -n --config" -- "$cur") )
            ;;
        plugins)
            COMPREPLY=( $(compgen -W "--load --discover --json --config" -- "$cur") )
            ;;
        completion)
            COMPREPLY=( $(compgen -W "bash zsh fish" -- "$cur") )
            ;;
    esac
    return 0
}
complete -F _codesage codesage
`

const zshCompletion = `#compdef codesage
# zsh completion for codesage — add to fpath or:  source <(codesage completion zsh)
_codesage() {
  local -a subcommands
  subcommands=(
    'index:build/refresh the knowledge graph'
    'query:ranked search over symbols'
    'graph:callers/callees traversal'
    'watch:live re-indexing'
    'serve:HTTP API (v1)'
    'export:graph dumps (json/dot/mermaid)'
    'stats:index statistics'
    'plugins:manage Go plugins'
    'config:show effective configuration'
    'completion:shell completion scripts'
    'version:version info'
  )
  if (( CURRENT == 2 )); then
    _describe 'command' subcommands
  fi
}
compdef _codesage codesage
`

const fishCompletion = `# fish completion for codesage — add to ~/.config/fish/completions/codesage.fish
function __fish_codesage_needs_command
    set cmd (commandline -opc)
    if [ (count $cmd) -eq 1 ]
        return 0
    end
    return 1
end

complete -c codesage -n '__fish_codesage_needs_command' -a 'index query graph watch serve export stats plugins config completion version' -f
complete -c codesage -s v -l verbose -d 'verbose logging'
complete -c codesage -l config -r -d 'config file'
complete -c codesage -l no-color -d 'disable ANSI colors'
complete -c codesage -s n -l limit -r -d 'max results' -n '__fish_seen_subcommand_from query'
complete -c codesage -l json -d 'JSON output' -n '__fish_seen_subcommand_from query export stats'
`
