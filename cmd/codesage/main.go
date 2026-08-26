// Command codesage — zero-dependency codebase intelligence engine.
//
// Usage:
//
//	codesage index [dir]          index a codebase into a knowledge graph
//	codesage query  "symbol"      ranked search over symbols
//	codesage graph  <symbol>      callers / callees traversal
//	codesage watch  [dir]         live re-indexing on file changes
//	codesage serve                HTTP API (v1) for agents & editors
//	codesage export               graph dumps (json / dot / mermaid)
//	codesage stats                index statistics
//	codesage plugins              load Go plugins (scanners/hooks)
//	codesage config               show effective configuration
//	codesage completion           shell completion scripts
//	codesage version              version info
package main

import (
	"fmt"
	"os"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		printRootHelp(os.Stdout, globalFlags{})
		return 0
	}
	switch args[0] {
	case "index":
		return cmdIndex(args[1:])
	case "query", "q":
		return cmdQuery(args[1:])
	case "graph":
		return cmdGraph(args[1:])
	case "watch":
		return cmdWatch(args[1:])
	case "serve":
		return cmdServe(args[1:])
	case "export":
		return cmdExport(args[1:])
	case "stats":
		return cmdStats(args[1:])
	case "plugins":
		return cmdPlugins(args[1:])
	case "config":
		return cmdConfig(args[1:])
	case "completion":
		return cmdCompletion(args[1:])
	case "version", "--version":
		return cmdVersion(args[1:])
	case "help", "-h", "--help":
		printRootHelp(os.Stdout, globalFlags{})
		return 0
	default:
		fmt.Fprintf(os.Stderr, "codesage: unknown command %q\n\n", args[0])
		printRootHelp(os.Stderr, globalFlags{})
		return 2
	}
}
