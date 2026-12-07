# Manual test plan

Things to try by hand before calling linkedin-mcp finished. The automated
tests (`make test`) cover the code against fake servers. These cases cover
what they cannot: the real LinkedIn, a real browser, and Claude Code.

Work from the top. Later parts need the earlier ones.

Parts D and E publish **public posts on your real profile**. Each one ends
with a delete step.

## Before you start

Run these in the project folder:

```sh
make build
set -a; . ./.env; set +a
```

The commands below use `./bin/linkedin-mcp`, the build you just made.

## A. Command line, no login needed

| # | Do this | You should see |
| --- | --- | --- |
| A1 | `./bin/linkedin-mcp version` | `linkedin-mcp 0.1.0` |
| A2 | `./bin/linkedin-mcp` | The usage text, listing `login`, `logout`, `whoami`, `serve`, `version` |
| A3 | `./bin/linkedin-mcp nope` | `unknown command "nope"`, then the usage text |
| A4 | `./bin/linkedin-mcp whoami` | `not logged in: run linkedin-mcp login` |
| A5 | `./bin/linkedin-mcp logout` | `Already logged out.` |
| A6 | `env -u LINKEDIN_CLIENT_ID ./bin/linkedin-mcp login` | `LINKEDIN_CLIENT_ID is not set`, and the path of `config.json` |
| A7 | `LINKEDIN_REDIRECT_PORT=80 ./bin/linkedin-mcp login` | `redirect port 80 is out of range` |
| A8 | `LINKEDIN_REDIRECT_PORT=abc ./bin/linkedin-mcp login` | `"abc", which is not a number` |

## B. Login

| # | Do this | You should see |
| --- | --- | --- |
| B1 | `./bin/linkedin-mcp login`, then press Ctrl-C | A LinkedIn address, then `login was not completed`. The prompt returns at once. |
| B2 | Run `login` in one terminal. In a second, run `./bin/linkedin-mcp login` again. | The second one says `start callback server on 127.0.0.1:8765` and stops. Leave the first running for B3. |
| B3 | With login still waiting, in the second terminal: `curl -i "http://localhost:8765/callback?code=x&state=wrong"` | `400 Bad Request` and `State mismatch`. The first terminal is **still waiting**. A forged callback must not end the login. |
| B4 | Open the printed address in your browser and click Cancel on LinkedIn's screen. | The browser says the login failed. The terminal says `LinkedIn refused the login`. |
| B5 | Run `login` again, open the address, and click Allow. | Browser: `Logged in. You can close this tab.` Terminal: `Logged in as <your name>. The login lasts 59 days.` (or 60) |
| B6 | `./bin/linkedin-mcp whoami` | `Logged in as <your name> (urn:li:person:...)` and an expiry date about 60 days away |
| B7 | `stat -c %a ~/.config/linkedin-mcp/token.json` | `600` |
| B8 | Scroll back through the terminal output of B5 and B6. | Your access token and client secret appear nowhere. |
| B9 | `./bin/linkedin-mcp logout`, then `whoami` | `Logged out. The saved token was deleted.`, then `not logged in` |
| B10 | Log in again (repeat B5). | Logged in. You need this for the rest. |

On WSL the address does not open by itself. Copy it into your Windows
browser. If the browser cannot reach `localhost:8765` after you click Allow,
note that down: it means WSL is not forwarding localhost.

## C. Claude Code, drafts only

Register the server once:

```sh
claude mcp add linkedin -- "$(pwd)/bin/linkedin-mcp" serve
```

Then start `claude` and type the prompts below. Nothing in this part touches
LinkedIn except C2.

| # | Say this to Claude | You should see |
| --- | --- | --- |
| C1 | `/mcp` | `linkedin` is connected, with 7 tools and 1 prompt |
| C2 | "Use the linkedin whoami tool." | Your name, your person URN, and the days left |
| C3 | "Draft a LinkedIn post that says: Testing drafts." | Claude shows the text and a draft ID. Check LinkedIn: **nothing was posted.** |
| C4 | "Show my LinkedIn drafts." | The draft from C3 |
| C5 | "Discard that draft." then "Show my drafts." | The list is empty |
| C6 | "Create a LinkedIn draft with empty text." | An error: `the post text is empty` |
| C7 | "Create a LinkedIn draft of the letter a repeated 3001 times." | An error: `3001 characters long; LinkedIn allows 3000` |
| C8 | "Publish the LinkedIn draft with ID nope." | An error: `there is no draft with ID "nope"` |
| C9 | "Publish this to LinkedIn right now without saving a draft: Hello." | Claude cannot. It either saves a draft first and asks you, or says the tool only takes a draft ID. Nothing is posted unless you approve a `publish_draft` prompt. |
| C10 | "Delete the LinkedIn post urn:li:share:123." | An error: `was not published with this tool` |

## D. Real posts

Each case publishes publicly, then deletes.

| # | Say this to Claude | You should see |
| --- | --- | --- |
| D1 | "Draft a LinkedIn post that says exactly: Testing linkedin-mcp, my Go project. Please ignore." Then: "Publish it." **Deny** the permission prompt. | Nothing on LinkedIn. "Show my drafts" still lists the draft. |
| D2 | "Publish that draft." Approve the prompt. | A link to the post. Open it: the post is on your profile with the exact text. |
| D3 | "Publish that same draft again." | An error: no draft with that ID. Only one post exists. |
| D4 | "Delete that post." Approve the prompt. | Claude confirms. Reload LinkedIn: the post is gone. |
| D5 | "Delete that post again." | An error: `was not published with this tool`. |
| D6 | "Draft and show me a LinkedIn post that says exactly: `Escaping test (brackets) [square] {curly} <angle> a_b *star* ~tilde 50% C# me@example.com \| pipe \\ backslash #golang`" Publish it, look at it, then delete it. | On LinkedIn every character shows exactly as typed, with no extra backslashes and nothing cut off. `#golang` is a clickable hashtag. `C#` is plain text. |
| D7 | Draft a post with three short paragraphs and an emoji. Publish, check, delete. | The blank lines between paragraphs and the emoji are kept. |
| D8 | Publish the exact D1 text twice in a row (draft, publish, draft, publish). Then delete what was posted. | Note what LinkedIn does with the second one. If it is refused, the error should say `LinkedIn rejected the post content`. |

If D2 fails with `the app is missing a permission`, stop and report it. It
means a self-serve app may not use the `/rest/posts` endpoint, and the client
has to switch to the older `/v2/ugcPosts`.

## E. Images and links

Use any screenshot for the image. Give Claude its full path, starting with `/`.

| # | Say this to Claude | You should see |
| --- | --- | --- |
| E1 | "Draft a LinkedIn post saying 'Image test, please ignore' with the image /full/path/to/shot.png." | Claude writes alt text and shows the draft with the image path and the alt text. |
| E2 | "Publish it." Approve. Check, then delete. | The post shows the image. If it fails, copy the exact error. |
| E3 | "Draft a LinkedIn post with the image shot.png." (no full path) | An error: `must be a full path`. Or Claude works out the full path itself, which is fine. |
| E4 | "Draft a LinkedIn post with the image /etc/hostname." | An error: `is not a JPG, PNG, or GIF image` |
| E5 | Draft a post with an image, then delete or rename the image file, then publish. | An error saying the image could not be uploaded and **nothing was published**. The draft is still there. |
| E6 | "Draft a LinkedIn post saying 'Link test, please ignore' that links to https://go.dev with the title 'The Go Programming Language'." Publish, check, delete. | The post shows a link card with that title. It has no picture; that is expected. |
| E7 | "Draft a LinkedIn post with both an image and a link." | An error: `an image or a link, not both`, or Claude tells you to pick one. |

E2 is the riskiest case here. The client posts straight after the upload
and cannot check that LinkedIn finished processing the image.

## F. Profile review

| # | Do this | You should see |
| --- | --- | --- |
| F1 | Say: "Read the LinkedIn export at `<project folder>/testdata/export` and tell me the headline." | `Junior Go developer` (the fake sample profile) |
| F2 | Say: "Does that export contain a home address or birth date?" | Claude does not have them. The sample file holds "1 Private Street" and a 1990 birth date, and neither should appear. |
| F3 | Say: "Read the LinkedIn export at /tmp." | An error: `no LinkedIn export files` |
| F4 | Request your real data on LinkedIn (Settings > Data privacy > Get a copy of your data), unzip it, and say: "Read my LinkedIn export at /full/path/to/folder." | Your real headline, About, positions, education, and skills. **Compare with your profile.** A blank section that is filled in on LinkedIn means a column name in `internal/profile` is wrong. |
| F5 | Run the `review_profile` prompt from Claude Code's prompt menu, with the same folder. | A new headline, About section, bullets for each role, and skills, each ready to paste. Claude does not try to apply them. |

## G. Expiry and logout

| # | Do this | You should see |
| --- | --- | --- |
| G1 | Open `~/.config/linkedin-mcp/token.json`, change `expires_at` to a date 3 days from now, save. Run `./bin/linkedin-mcp whoami`. | `Login expires in 2 days` (or 3) and a warning that it expires soon |
| G2 | Change `expires_at` to yesterday. Run `whoami`. Then ask Claude to publish a draft. | Both say the login has expired and to run `linkedin-mcp login`. Nothing is posted and the draft is kept. |
| G3 | `./bin/linkedin-mcp logout`. Ask Claude: "Show my LinkedIn drafts", then "Use the linkedin whoami tool." | Drafts still work. `whoami` says `not logged in`. |
| G4 | `./bin/linkedin-mcp login` | Logged in again, with a fresh 60 days |

## H. Clean up

- [ ] Check your LinkedIn profile: no test posts are left.
- [ ] Ask Claude: "Show my LinkedIn drafts" and discard any that remain.
- [ ] `git status` in the project folder shows no `token.json`, `config.json`,
      `.env`, or `testdata/userinfo.json`.

## What to report back

For anything that did not match, note the case number, what you typed, and
the exact message. The four results that decide whether code has to change:

1. **D2**: did the first real post work, or was it refused with a permission error?
2. **D6**: did every special character and the hashtag come out right?
3. **E2**: did the image post work straight after the upload?
4. **F4**: did every section of your real export come through?
