# linkedin-mcp

Let Claude write and publish posts on your own LinkedIn profile, with your
approval before anything goes out.

`linkedin-mcp` is a small program that runs on your computer and connects
[Claude Code](https://claude.com/claude-code) to your LinkedIn account
through the Model Context Protocol (MCP). You say "write a post about my new
project", Claude drafts it and shows you the text, and it is published only
after you say yes.

This project is not affiliated with, endorsed by, or sponsored by LinkedIn.

## What it can and cannot do

| | |
| --- | --- |
| Publish text posts to your profile | Yes |
| Posts with an image, or with a link card | Yes |
| Delete a post it published | Yes |
| Suggest rewrites of your headline, About, and experience | Yes, from your LinkedIn data export. You paste the changes in yourself. |
| Edit your profile directly | No. LinkedIn has no public API for it. |
| Read your feed, post statistics, comments, or messages | No. LinkedIn restricts these to partners. |
| Mention people with `@` | No |

It uses only LinkedIn's official API. It never drives a browser or scrapes
pages.

## Setup

You need a LinkedIn account, [Go](https://go.dev/dl/) 1.26 or newer, and
Claude Code. Setup takes about 15 minutes. Each person uses their own
LinkedIn developer app, so your credentials never leave your computer.

### 1. Install

```sh
go install github.com/Mr-Mooncake/linkedin-mcp/cmd/linkedin-mcp@latest
```

This puts `linkedin-mcp` in `~/go/bin`. Make sure that folder is on your
`PATH`, then check it runs:

```sh
linkedin-mcp version
```

Prebuilt binaries for Linux, macOS, and Windows are attached to each
[release](https://github.com/Mr-Mooncake/linkedin-mcp/releases), if you would
prefer not to install Go.

### 2. Create a LinkedIn Page

LinkedIn requires every developer app to be linked to a Company Page, even
an app that only posts to a personal profile. A bare placeholder is enough,
and your posts do not appear on it.

1. Go to <https://www.linkedin.com/company/setup/new/> and choose "Company".
2. Fill in a name, any industry, size "0-1 employees", and type
   "Self-employed", then create the page.

If LinkedIn says you do not have enough connections to create a Page, add
more connections and try again, or ask the admin of an existing Page to
approve your app in step 3.

### 3. Create a LinkedIn developer app

1. Go to <https://www.linkedin.com/developers/apps> and click "Create app".
2. Give it a name, select your Page, upload any square image as the logo,
   and create it.
3. On the app's **Settings** tab, click "Verify" next to the Page, generate
   the URL, open it, and approve.
4. On the **Products** tab, request access to both:
   - Sign In with LinkedIn using OpenID Connect
   - Share on LinkedIn
5. On the **Auth** tab, under "Authorized redirect URLs for your app", add:

   ```
   http://localhost:8765/callback
   ```

6. Still on the **Auth** tab, check that the OAuth 2.0 scopes list shows
   `openid`, `profile`, `email`, and `w_member_social`.

### 4. Give linkedin-mcp your app's credentials

Copy the Client ID and Client Secret from the **Auth** tab into a config
file. Run `linkedin-mcp login` once to see where the file goes on your
system; on Linux it is `~/.config/linkedin-mcp/config.json`:

```json
{
  "client_id": "your client id",
  "client_secret": "your client secret"
}
```

Then make it readable only by you:

```sh
chmod 600 ~/.config/linkedin-mcp/config.json
```

You can use the environment variables `LINKEDIN_CLIENT_ID` and
`LINKEDIN_CLIENT_SECRET` instead. They take priority over the file.

Treat the client secret like a password. Do not commit it or share it.

### 5. Log in

```sh
linkedin-mcp login
```

It prints a LinkedIn address. Open it in your browser, click Allow, and the
terminal confirms who you are logged in as. Check any time with:

```sh
linkedin-mcp whoami
```

The login lasts 60 days. LinkedIn gives no way to renew it automatically, so
run `linkedin-mcp login` again when `whoami` warns that it is about to
expire.

### 6. Connect it to Claude Code

```sh
claude mcp add linkedin -- linkedin-mcp serve
```

Start Claude Code and try:

> Write a LinkedIn post about what I learned this week and show me the draft.

## Using it

You use linkedin-mcp by talking to Claude Code. You never call the tools
yourself; Claude picks them.

### Your first post

1. Start Claude Code in any folder and check the connection:

   > Use the linkedin whoami tool.

   Claude should answer with your name and the days left on your login. You
   can also type `/mcp` to see that `linkedin` is connected.

2. Ask for a post:

   > Write a LinkedIn post about finishing my Lem-In project. Keep it under
   > 100 words and add two hashtags.

   Claude writes the text, saves it as a draft, and shows it to you. Nothing
   is on LinkedIn yet.

3. Change it as often as you like:

   > Make it less formal and drop the second paragraph.

   Claude discards the old draft and saves a new one.

4. Publish:

   > Looks good, publish it.

   Claude Code asks for permission to run `publish_draft`. Approve it, and
   Claude gives you the link to the live post.

5. If you change your mind:

   > Delete that post.

### Things you can ask

| You say | What happens |
| --- | --- |
| "Draft a post about X" | Saves a draft and shows it |
| "Show my drafts" | Lists drafts that are not published |
| "Discard the draft about X" | Deletes that draft |
| "Publish the draft about X" | Publishes it after you approve the prompt |
| "Post this with the image /full/path/shot.png" | Drafts a post with the image and alt text |
| "Share https://example.com with a short comment" | Drafts a post with a link card |
| "Delete the post you just published" | Removes it from LinkedIn |
| "Which LinkedIn account am I on?" | Shows the account and days left |
| "Review my LinkedIn profile from /full/path/export" | Suggests a new headline, About, and role bullets |

### The tools behind it

Claude has these tools:

| Tool | What it does | Calls LinkedIn? |
| --- | --- | --- |
| `whoami` | Shows the connected account and days left on the login | Yes (read) |
| `create_draft` | Saves a post locally and returns a draft ID | No |
| `list_drafts` | Lists saved drafts | No |
| `discard_draft` | Deletes a draft | No |
| `publish_draft` | Publishes one draft by ID and returns the post's URL | Yes (write) |
| `delete_post` | Deletes a post that `publish_draft` published | Yes (write) |
| `read_profile_export` | Reads your profile from a LinkedIn data export | No |

**Images.** Ask for a post with an image and give the file's full path. JPG,
PNG, and GIF files up to 10 MB work. Every image needs alt text, a short
description for people who cannot see it; Claude will write one for you to
check.

**Links.** Ask for a post with a link. LinkedIn does not read the page for
posts made through the API, so the link card needs a title, and gets no
preview picture.

**Hashtags** such as `#golang` work as normal.

### The safety rule

`publish_draft` accepts a draft ID and nothing else. Claude cannot publish
text that was not first saved as a draft and returned to the conversation.
Keep Claude Code's permission prompt switched on for `publish_draft` and
`delete_post`, so each one waits for your click.

Posts are public. `delete_post` only removes posts made with this tool, and
a deleted post cannot be restored.

### Reviewing your profile

LinkedIn offers no API for profiles, so this works from a copy of your data:

1. On LinkedIn, open Settings > Data privacy > Get a copy of your data.
   Choose the larger archive, or pick "Profile" and "Positions". LinkedIn
   emails a download link, usually within minutes for a small selection.
2. Unzip the archive.
3. In Claude Code, run the `review_profile` prompt and give it the full path
   of the unzipped folder. Or ask: "Read my LinkedIn export at
   /full/path/to/folder and suggest a better headline and About section."

Claude returns a new headline, About section, and bullet points for each
role, ready to paste into LinkedIn. Your address and birth date, which are
also in the export, are not read.

## Settings

| Setting | Environment variable | `config.json` key | Default |
| --- | --- | --- | --- |
| App client ID | `LINKEDIN_CLIENT_ID` | `client_id` | none, required |
| App client secret | `LINKEDIN_CLIENT_SECRET` | `client_secret` | none, required |
| Login redirect port | `LINKEDIN_REDIRECT_PORT` | `redirect_port` | `8765` |

If another program already uses port 8765, pick another port from 1024 to
65535, and add `http://localhost:<port>/callback` to your app's authorized
redirect URLs.

## Where your data is kept

Everything stays on your computer, in your user config folder
(`~/.config/linkedin-mcp/` on Linux, `~/Library/Application Support/linkedin-mcp/`
on macOS, `%AppData%\linkedin-mcp\` on Windows):

| File | Contents |
| --- | --- |
| `config.json` | Your app's client ID and secret |
| `token.json` | Your LinkedIn access token. Created readable only by you. |
| `drafts.json` | Saved drafts and the list of posts this tool published |

`linkedin-mcp logout` deletes `token.json`. To disconnect fully, also remove
the app's access under LinkedIn Settings > Data privacy > Permitted services.

## Troubleshooting

| Message | What to do |
| --- | --- |
| `not logged in` or `login has expired` | Run `linkedin-mcp login`. |
| `LINKEDIN_CLIENT_ID is not set` | Create `config.json` as in step 4. |
| `start callback server on 127.0.0.1:8765` | Another program uses the port, or a login is already waiting. Close it, or change the port under Settings. |
| The browser says the redirect URL does not match | Add `http://localhost:8765/callback` to the app's authorized redirect URLs, exactly as written. |
| `the app is missing a permission` | Check that "Share on LinkedIn" is added on the app's Products tab, then log in again. |
| `LinkedIn rejected the post content` | LinkedIn refuses a post identical to a recent one. Change the text. |
| `request limit was reached` | LinkedIn allows about 150 requests per member per day. Wait until midnight UTC. |
| Login never finishes under WSL or over SSH | The browser must be able to reach `localhost:8765` on the machine running `linkedin-mcp`. Run login on the same machine as the browser. |

## Development

```sh
git clone https://github.com/Mr-Mooncake/linkedin-mcp.git
cd linkedin-mcp
make build            # build ./bin/linkedin-mcp
make test             # run the tests
make check            # vet + test + staticcheck
make run ARGS=whoami  # run a subcommand without building
```

Tests never call LinkedIn. They run against fake servers.

For local work you can keep credentials in a `.env` file instead of
`config.json`. Copy `.env.example` to `.env`, fill it in, and load it with
`set -a; . ./.env; set +a`. `.env` is git-ignored.

To use your local build from Claude Code:

```sh
claude mcp add linkedin -- "$(pwd)/bin/linkedin-mcp" serve
```

| Path | Purpose |
| --- | --- |
| `cmd/linkedin-mcp/` | Entry point and subcommands |
| `internal/config/` | Reads env vars and the config file |
| `internal/auth/` | OAuth login, callback server, token store |
| `internal/linkedin/` | LinkedIn API client: userinfo, posts, images |
| `internal/drafts/` | Local draft store |
| `internal/profile/` | Parses the LinkedIn data export |
| `internal/mcpserver/` | MCP tools and the profile review prompt |
| `testdata/` | Fake API responses and a fake data export |
| `docs/linkedin-api-notes.md` | What LinkedIn's API docs say, with sources |
| `docs/manual-tests.md` | Cases to try by hand against the real LinkedIn |

To publish a release, push a tag such as `v0.1.0`. The release workflow
builds the binaries and attaches them to a GitHub release.

## License

MIT. See [LICENSE](LICENSE).
