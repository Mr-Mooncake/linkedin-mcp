# LinkedIn API notes

Phase 0 research, read from LinkedIn's docs on Microsoft Learn on 2026-12-07.
Nothing here has been tested with a real token yet. The open questions at the
end need one.

## Sign in (OpenID Connect)

- Scopes: `openid profile email`.
- Userinfo: `GET https://api.linkedin.com/v2/userinfo` with
  `Authorization: Bearer <token>`.
- Response fields: `sub`, `name`, `given_name`, `family_name`, `picture`,
  `locale`, and optionally `email` and `email_verified`.
- `locale` is an object, `{"country": "US", "language": "en"}`, not the
  string the docs' sample shows. Confirmed with a real token on 2026-12-07.
- Person URN for posting: `urn:li:person:<sub>`.
- Discovery document:
  `https://www.linkedin.com/oauth/.well-known/openid-configuration`.

Source: [Sign In with LinkedIn using OpenID Connect](https://learn.microsoft.com/en-us/linkedin/consumer/integrations/self-serve/sign-in-with-linkedin-v2)
(page updated 2024-08-08).

## OAuth (authorization code flow)

| Item | Value |
| --- | --- |
| Authorization URL | `https://www.linkedin.com/oauth/v2/authorization` |
| Token URL | `https://www.linkedin.com/oauth/v2/accessToken` |
| Authorization params | `response_type=code`, `client_id`, `redirect_uri`, `scope`, optional `state` |
| Token params | `grant_type=authorization_code`, `code`, `client_id`, `client_secret`, `redirect_uri` |
| Authorization code lifetime | 30 minutes |
| Access token lifetime | 60 days (`expires_in: 5184000`) |
| Refresh tokens | Only "a limited set of partners". Assume none. |

Redirect URL rules: absolute URL, must match one configured on the app, no
`#`, query parameters are ignored.

Source: [Authorization Code Flow](https://learn.microsoft.com/en-us/linkedin/shared/authentication/authorization-code-flow)
(page updated 2026-05-15).

## Posting

LinkedIn documents two endpoints. The plan assumed the newer one.

| | Posts API (newer) | UGC API (older) |
| --- | --- | --- |
| Create | `POST https://api.linkedin.com/rest/posts` | `POST https://api.linkedin.com/v2/ugcPosts` |
| Scope | `w_member_social` | `w_member_social` |
| Headers | `Linkedin-Version: YYYYMM`, `X-Restli-Protocol-Version: 2.0.0`, `Content-Type: application/json` | `X-Restli-Protocol-Version: 2.0.0` |
| Text field | `commentary` (little text format) | `specificContent."com.linkedin.ugc.ShareContent".shareCommentary.text` |
| New post ID | `x-restli-id` response header, status 201 | `X-RestLi-Id` response header, status 201 |
| Images | Images API (not read yet) | `POST /v2/assets?action=registerUpload`, recipe `urn:li:digitalmediaRecipe:feedshare-image` |
| Page updated | 2026-05-13 | 2023-12-14 |

Posts API text post body:

```json
{
  "author": "urn:li:person:<sub>",
  "commentary": "Sample text Post",
  "visibility": "PUBLIC",
  "distribution": {
    "feedDistribution": "MAIN_FEED",
    "targetEntities": [],
    "thirdPartyDistributionChannels": []
  },
  "lifecycleState": "PUBLISHED",
  "isReshareDisabledByAuthor": false
}
```

Delete: `DELETE https://api.linkedin.com/rest/posts/{URL-encoded post URN}`
with `X-RestLi-Method: DELETE` plus the two headers above. Success is 204.
Post URNs look like `urn:li:share:<id>` or `urn:li:ugcPost:<id>`.

Rate limits on the Share on LinkedIn page: 150 requests per member per day
and 100,000 per application per day, counted in UTC.

Sources: [Posts API](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/posts-api),
[Share on LinkedIn](https://learn.microsoft.com/en-us/linkedin/consumer/integrations/self-serve/share-on-linkedin).

## Images and links

Image upload takes two calls:

1. `POST https://api.linkedin.com/rest/images?action=initializeUpload` with
   body `{"initializeUploadRequest": {"owner": "urn:li:person:<sub>"}}`. The
   response has `value.uploadUrl` and `value.image` (`urn:li:image:...`).
2. `PUT` the file bytes to `uploadUrl`, with the `Authorization` header.
   The docs' sample answers 201.

Then attach it to the post:

```json
"content": { "media": { "id": "urn:li:image:...", "altText": "..." } }
```

- Formats: JPG, PNG, GIF. Fewer than 36,152,320 pixels. The docs give no
  byte limit; the client caps files at 10 MB.
- Alt text: at most 4,086 characters.
- `w_member_social` is enough to upload, but cannot `GET /rest/images`, so
  the client cannot check that an image finished processing.

A link card is an article:

```json
"content": { "article": { "source": "https://...", "title": "...", "description": "..." } }
```

"The Posts API does not support URL scraping for article post creation", so
the title must be sent. A thumbnail needs an uploaded image URN; the client
sends none.

Sources: [Images API](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/images-api)
(page updated 2026-06-24), [Posts API](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/posts-api).

## Escaping post text (little text format)

The `commentary` field is not plain text. These 15 characters are reserved
and each needs a backslash in front to appear as written:

```
| { } @ [ ] ( ) < > # \ * _ ~
```

"All reserved characters need to be escaped with a backslash, even if those
characters are not used in one of the supported elements or templates."

- A hashtag is written as plain `#word` and must not be escaped.
  `EscapeText` leaves `#` alone when it starts a word and is followed by
  letters or digits, and escapes it everywhere else.
- A mention is `@[Name](urn:li:person:123)`. This tool does not support
  mentions, so every `@` is escaped.
- The docs state no rule for newlines; their sample uses plain `\n`.

Source: [little Text Format](https://learn.microsoft.com/en-us/linkedin/marketing/community-management/shares/little-text-format)
(page updated 2025-10-16).

## API version

- Header name: `Linkedin-Version`.
- Latest version on 2026-12-07: `202611`.
- Each version is supported for at least one year. `202601` is sunset on
  2027-01-15.

Source: [Versioning](https://learn.microsoft.com/en-us/linkedin/marketing/versioning)
(page updated 2026-11-16).

## Scope table check

| Claim in the plan | Result |
| --- | --- |
| `openid profile email` gives name, photo, email via `/v2/userinfo` | Confirmed |
| `w_member_social` publishes posts | Confirmed |
| `w_member_social` deletes your own posts | Delete endpoint confirmed; the scope for it is not stated on the pages read |
| `r_member_social` is restricted | Confirmed ("approved users only") |
| No refresh token for self-serve apps, about 60 days of access | Confirmed |
| Post limit of 3,000 characters | Not stated on the pages read |

## Open questions

- Which endpoint does a self-serve app get? The Share on LinkedIn product
  page only documents `/v2/ugcPosts`. The Posts API page says it replaces
  ugcPosts and lists `w_member_social`, but it sits under the Community
  Management docs. Test `/rest/posts` with a real token first, and fall back
  to `/v2/ugcPosts` on a 403.
- Is `http://localhost:8765/callback` accepted as a redirect URL? The docs
  say to add the URL "via HTTPS" and do not mention localhost. The developer
  portal will answer this when the URL is added.
- Is 3,000 characters the real limit on `commentary`? The docs name the
  error (`400 FIELD_LENGTH_TOO_LONG`) but give no number. The client checks
  for 3,000 before sending.
- Does `https://www.linkedin.com/feed/update/<urn>/` work for
  `urn:li:share:` posts? The docs only show it for `urn:li:ugcPost:`.
- Does a post created right after an image upload work, or must the image
  finish processing first? The docs do not say, and a member token cannot
  poll the image's status.
- Do image and article posts work with a person as author? Every sample in
  the docs uses an organization.
- The data export column names in `internal/profile` were written from
  memory, not from a real export. Check them against a real one.
