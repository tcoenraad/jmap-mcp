# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project uses
[Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- Shared mailboxes: other mail accounts in the JMAP session of a connected account, such as group
  mailboxes the user is a member of, appear in `list_accounts` (`shared`, `via`) and are used by the
  mail tools when passed as `account`. They are never the implicit account; calendar and contact
  tools refuse them.
- Optional stateless Streamable HTTP transport for `serve`, enabled with `--stateless` or
  `JMAP_MCP_STATELESS=true`.
- The RFC 8707 resource indicator: when the JMAP host's RFC 9728 metadata names a resource on its
  own origin, it is sent in the authorization, device and token requests, and the mail scope is
  requested when that metadata advertises it. An OpenID provider supporting resource indicators,
  such as Pocket ID, then issues tokens for the JMAP server with only the mail scope, so jmap-mcp
  no longer needs to reuse the JMAP server's web client.
- Calendars over JMAP for Calendars, shaped like the mail tools: `list_calendars`, `search_events`
  (a time range with recurrences expanded by the server) and `get_event`. They are
  registered when an account grants calendars, and the calendars scope is requested alongside the
  mail scope when advertised; accounts connected earlier must reconnect to grant it.
- `create_event`, `update_event` and `delete_events`: create, change (also one occurrence) and
  delete events, invite or uninvite people and reply to invitations. Every change is confirmed by
  the user, and the confirmation names who the server will email (iTIP); without participants
  nothing is emailed. The tool surface limit goes from 15 to 20.
- Confirmations are a plain accept or decline, without a checkbox. Calendar changes are confirmed
  by the bridge only when the server will email someone; other changes rely on the client's own
  approval of write tools.
- `--client-approval` (`JMAP_MCP_CLIENT_APPROVAL`): the client's approval of a tool call is enough to
  send and to email calendar changes, as with a mail app's Send button; permanent deletion, filtering
  rules and the out-of-office reply are still confirmed by the bridge.
- Forwarding (`forward_email_id` in `create_draft` and `send_email`) with the original attachments,
  scheduled sending (`send_at`, SMTP FUTURERELEASE), and email categories: `add_categories` and
  `remove_categories` in `update_emails`, a `category` filter in `search_emails`.
- Calendars: `find_free_time` from the server's availability (JMAP principals), `scope:
  this_and_following` in `update_event` to split a series like mail apps do, `show_as`,
  `categories` and `private` on events, and `reply_comment` with a reply to an invitation.
- Contacts over JMAP for Contacts (RFC 9610): `search_contacts`, `get_contact`, `create_contact`,
  `update_contact` and `delete_contacts`; the contacts scope is requested when advertised.
- `list_scheduled_emails` and `cancel_scheduled_emails`: a cancelled message goes back to Drafts.
- `--allowed-redirects` (`JMAP_MCP_ALLOWED_REDIRECTS`): `serve` only accepts OAuth clients whose redirect
  URIs are on the listed hosts (or loopback), so a phishing link cannot connect an unknown application.

### Fixed

- ChatGPT could not connect to `serve`: its Client ID Metadata Document prefers `private_key_jwt`
  but also lists `none` in `token_endpoint_auth_methods_supported` (MCP SEP-3149), and the bridge
  rejected it as an unknown application. Such documents are now served as public clients with PKCE,
  unless they name a loopback redirect address.
- Dynamic client registration with Stalwart 1.x, which refuses the device grant to dynamically
  registered clients: the local mode registers again without it and then signs in through the
  browser only.

### Changed

- Dependencies: the JMAP library moved to its new module path `sarak.sh/mikluko/jmap` (v0.28.1),
  with current releases of the MCP SDK, `jsonschema-go`, `html2text` and `golang.org/x/net`; the
  image runs on distroless Debian 13; code uses current Go idioms (`new(expr)`, `strings.Cut`,
  `strings.SplitSeq`, `maps.Copy`, range over int).

## [0.3.0] - 2026-10-24

### Added

- Mail servers that delegate sign-in to an external OpenID provider, such as Stalwart with an OIDC
  directory behind Authentik: the `email` scope is requested when the provider advertises it, and
  `jmap-mcp client add` declares a static client for the local mode.

### Changed

- When the authorization server does not support dynamic client registration, the sign-in error
  names it and explains how to declare a static client.

### Fixed

- A rotated refresh token is saved even when the access token issued with it is unchanged.

## [0.2.0] - 2026-10-24

### Added

- `create_folder` tool: creates a folder, at the top level or inside a parent folder.

## [0.1.1] - 2026-10-23

### Added

- Homebrew cask in [kOlapsis/homebrew-tap](https://github.com/kOlapsis/homebrew-tap):
  `brew install --cask kolapsis/tap/jmap-mcp`.

### Changed

- Vulnerabilities are reported through GitHub private reporting only.

## [0.1.0] - 2026-10-23

First release.

### Added

- JMAP core: autodiscovery from an email address (DNS SRV `_jmap._tcp`, then
  `/.well-known/jmap`), session handling tolerant of unknown capabilities,
  blob upload and download, JMAP error model.
- SSRF guard for every outbound request: HTTPS only, no private, loopback or
  link-local destinations, checked at connection time, limited redirects.
- Compact email representation: summaries, full messages with HTML converted
  to text and bodies truncated with an explicit flag.
- Read tools over stdio: `list_accounts`, `list_mailboxes`, `search_emails`,
  `get_email`, `get_thread`, `get_attachment`, and the `jmap-mcp://status`
  resource.
- Local OAuth for the stdio mode: the process discovers the mail server's
  authorization server (RFC 9728, RFC 8414, OpenID discovery), registers
  itself as a public client (RFC 7591), signs in through the browser with a
  loopback redirect and PKCE, or through the device flow (RFC 8628) when no
  browser can be opened. Tokens are refreshed transparently.
- `connect_account` tool; the email address is asked by elicitation when the
  client supports it. Several accounts can be connected; when no default is
  set, the account is asked once and remembered.
- Write tools: `update_emails` (read, flagged), `move_emails` (by id, role or
  name), `delete_emails` (trash by default, permanent destruction only after
  confirmation), `create_draft` (replies with In-Reply-To, References, quote
  and reply-all recipients, attachments uploaded to the server) and
  `send_email` (disabled unless `--enable-send`; every message is confirmed by
  the user through elicitation, or by an explicit `confirm` argument when the
  client cannot ask).
- Optional tools registered only when the server announces the capability:
  `list_identities` and `send_email` (submission), `vacation_response`,
  `sieve_scripts` (RFC 9661, changes confirmed by the user).
- Elicitation works with clients on the 2026-07-28 protocol (multi round-trip
  requests) and with older clients (direct `elicitation/create`).
- HTTP mode (`jmap-mcp serve`) for remote clients such as Claude.ai and
  Claude Code: OAuth 2.1 resource server (RFC 9728 metadata, audience check on
  every request), minimal authorization server (RFC 8414 metadata, PKCE S256,
  RFC 8707 resource indicators, dynamic registration, Client ID Metadata
  Documents, refresh token rotation with reuse detection, revocation) and
  OAuth client of the mail server. Mail tokens never reach the MCP client.
- Consent page asking only for the email address; sign-in happens on the mail
  server. Fallback `/admin` page to enter a statically declared client when the
  mail server refuses dynamic registration.
- Short-lived signed attachment URLs, public URL derived from `X-Forwarded-*`,
  security headers, rate limiting on the OAuth endpoints, one MCP server per
  user.
- Encrypted SQLite store (AES-GCM, master key generated on first start and
  kept in the OS keyring when available, otherwise in a 0600 file).
- Distribution: multi-arch distroless image on GHCR (non-root, `/data` volume,
  `healthcheck` command), Docker Compose example for Traefik, Caddy example,
  systemd unit, GoReleaser configuration (archives, checksums, SBOMs, image,
  Homebrew cask), Claude Desktop bundle (`.mcpb`), `server.json` for the MCP
  registry, CI and release workflows, an image workflow pushing
  `ghcr.io/kolapsis/jmap-mcp:main` on every change of the main branch,
  Dependabot.
- Security hardening after review: the JMAP host and its authorization server
  must share a registrable domain; the user identity comes from the verified
  ID token; mail tokens are not sent after cross-host redirects; confirmations
  are bound to the exact content and show the full message and attachment
  names; out-of-office changes and model-supplied account connections are
  confirmed; refresh tokens and revocation are bound to their client; a replayed
  authorization code revokes its tokens; the rate-limit key only trusts
  `X-Forwarded-For` from private addresses.
- Integration tests against Stalwart in Docker, and unit tests replaying the
  recorded JMAP exchanges.

[Unreleased]: https://github.com/kOlapsis/jmap-mcp/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/kOlapsis/jmap-mcp/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/kOlapsis/jmap-mcp/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/kOlapsis/jmap-mcp/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/kOlapsis/jmap-mcp/releases/tag/v0.1.0
