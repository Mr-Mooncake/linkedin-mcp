// Command linkedin-mcp connects Claude to a LinkedIn account over MCP.
package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `Usage: linkedin-mcp <command>

Commands:
  login    Connect a LinkedIn account (opens the browser)
  logout   Delete the saved token
  whoami   Show the connected account and days left on the token
  serve    Run the MCP server over stdio (started by Claude Code)
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes one subcommand and returns the process exit code.
// Everything goes to stderr except real command output: in serve mode
// stdout is the MCP channel, so nothing else may be written to it.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}

	switch args[0] {
	case "login", "logout", "whoami", "serve":
		// TODO: replace with the real command.
		fmt.Fprintf(stderr, "linkedin-mcp %s: not implemented yet\n", args[0])
		return 1
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "linkedin-mcp: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}
