# linkedin-mcp
wouldn't it be nice to let Claude post on linkedin?

## Development

Needs Go 1.26 or newer.

```sh
make build            # build ./bin/linkedin-mcp
make run ARGS=whoami  # run a subcommand without building
make test             # run the tests
make check            # vet + test + staticcheck
```

Credentials are read from the environment. Copy `.env.example` to `.env`,
fill in the client ID and secret from your LinkedIn developer app, and load
it into your shell (`set -a; . ./.env; set +a`). `.env` is git-ignored.

### Logging in

```sh
set -a; . ./.env; set +a
make build
./bin/linkedin-mcp login    # prints a LinkedIn URL; open it and allow access
./bin/linkedin-mcp whoami   # shows the account and days left
./bin/linkedin-mcp logout   # deletes the saved token
```

`login` waits up to five minutes for LinkedIn to redirect back to
`http://localhost:8765/callback`, so that URL must be an authorized redirect
URL on your LinkedIn app. The token is saved to `token.json` in your user
config folder (`~/.config/linkedin-mcp/` on Linux) with mode `0600`. It
lasts 60 days; LinkedIn gives self-serve apps no refresh token, so run
`login` again when it expires.

### Layout

| Path | Purpose |
| --- | --- |
| `cmd/linkedin-mcp/` | Entry point and subcommands: `login`, `logout`, `whoami`, `serve` |
| `internal/config/` | Reads env vars and the config file |
| `internal/auth/` | OAuth flow, callback server, token store |
| `internal/linkedin/` | LinkedIn API client: userinfo, posts, images |
| `internal/drafts/` | Local draft store (JSON file) |
| `internal/profile/` | Parses the LinkedIn data export CSVs |
| `internal/mcpserver/` | MCP tool definitions |
| `testdata/` | Sample API responses and a sample export |
