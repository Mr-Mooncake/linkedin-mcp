// Command linkedin-mcp connects Claude to a LinkedIn account over MCP.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/Mr-Mooncake/linkedin-mcp/internal/auth"
	"github.com/Mr-Mooncake/linkedin-mcp/internal/config"
	"github.com/Mr-Mooncake/linkedin-mcp/internal/drafts"
	"github.com/Mr-Mooncake/linkedin-mcp/internal/mcpserver"
)

const usage = `Usage: linkedin-mcp <command>

Commands:
  login    Connect a LinkedIn account (opens the browser)
  logout   Delete the saved token
  whoami   Show the connected account and days left on the token
  serve    Run the MCP server over stdio (started by Claude Code)
  version  Print the version

Settings (environment variables, or config.json in your config folder):
  LINKEDIN_CLIENT_ID       Client ID of your LinkedIn developer app
  LINKEDIN_CLIENT_SECRET   Client secret of that app
  LINKEDIN_REDIRECT_PORT   Port for the login redirect (default 8765)
`

// loginTimeout is how long login waits for the user to finish in the browser.
const loginTimeout = 5 * time.Minute

// warnDays is when whoami starts warning that the token is about to expire.
const warnDays = 7

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes one subcommand and returns the process exit code.
// In serve mode stdout is the MCP channel, so nothing else may be written
// to it there.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}

	var err error
	switch args[0] {
	case "login":
		err = login(stdout)
	case "logout":
		err = logout(stdout)
	case "whoami":
		err = whoami(stdout, time.Now())
	case "serve":
		err = serve()
	case "version", "-v", "--version":
		fmt.Fprintf(stdout, "linkedin-mcp %s\n", mcpserver.Version)
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "linkedin-mcp: unknown command %q\n\n%s", args[0], usage)
		return 2
	}

	if err != nil {
		fmt.Fprintf(stderr, "linkedin-mcp: %v\n", err)
		return 1
	}
	return 0
}

// tokenStore returns the store for token.json in the user's config folder.
func tokenStore() (auth.Store, error) {
	dir, err := config.Dir()
	if err != nil {
		return auth.Store{}, err
	}
	return auth.Store{Path: filepath.Join(dir, "token.json")}, nil
}

// serve runs the MCP server on stdin and stdout until Claude Code closes
// the connection. It starts even without a login, so the draft tools work
// and the others can say how to log in.
func serve() error {
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	store, err := tokenStore()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	err = mcpserver.Run(ctx, mcpserver.Deps{
		Drafts: drafts.New(filepath.Join(dir, "drafts.json")),
		Tokens: store,
	})
	if errors.Is(err, context.Canceled) {
		return nil // stopped with Ctrl-C
	}
	return err
}

func login(out io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	store, err := tokenStore()
	if err != nil {
		return err
	}

	// Stop waiting on Ctrl-C or after the timeout.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()

	tok, err := auth.Login(ctx, auth.Options{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Addr:         fmt.Sprintf("127.0.0.1:%d", cfg.Port()),
		Out:          out,
	})
	if err != nil {
		return err
	}
	if err := store.Save(tok); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nLogged in as %s. The login lasts %d days.\n", tok.Name, tok.DaysLeft(time.Now()))
	return nil
}

func logout(out io.Writer) error {
	store, err := tokenStore()
	if err != nil {
		return err
	}
	removed, err := store.Delete()
	if err != nil {
		return err
	}
	if removed {
		fmt.Fprintln(out, "Logged out. The saved token was deleted.")
	} else {
		fmt.Fprintln(out, "Already logged out.")
	}
	return nil
}

func whoami(out io.Writer, now time.Time) error {
	store, err := tokenStore()
	if err != nil {
		return err
	}
	tok, err := store.LoadValid(now)
	if err != nil {
		return err // ErrNotLoggedIn and ErrExpired both say to run login
	}

	days := tok.DaysLeft(now)
	fmt.Fprintf(out, "Logged in as %s (%s)\n", tok.Name, tok.PersonURN)
	fmt.Fprintf(out, "Login expires in %d days, on %s\n", days, tok.ExpiresAt.Local().Format("2 Jan 2006"))
	if days < warnDays {
		fmt.Fprintln(out, "Warning: the login expires soon. Run linkedin-mcp login to renew it.")
	}
	return nil
}
