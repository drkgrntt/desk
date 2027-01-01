# Deploy

Every step here touches production and needs the user's go-ahead.

## Before

- A Cloudflare tunnel hostname (`desk.example.com`) pointing at `http://localhost:8094`.
- A private Cloudflare R2 bucket and an API token limited to it (Object Read & Write).
- Port 8094 free on the server (`ss -ltn`). If not, change `PORT` and the tunnel.

## 1. Code and env

Clone the repo onto the server (or copy it with a `git bundle`), then `cp .env.example .env`,
`chmod 600 .env` and set:

| Name | Value |
|---|---|
| `APP_ENV` | `production` (backups run only with exactly this) |
| `PORT` | `8094` |
| `APP_BASE_URL` | `https://desk.example.com` |
| `TIMEZONE` | such as `America/Chicago` |
| `DB_HOST` `DB_PORT` | `localhost` `5432` |
| `DB_DATABASE` `DB_USERNAME` | `desk` |
| `DB_PASSWORD` | letters and digits |
| `R2_ACCOUNT_ID` `R2_ACCESS_KEY_ID` `R2_SECRET_ACCESS_KEY` `R2_BUCKET` | from Cloudflare; the bucket is `desk` |
| `BACKUP_HEARTBEAT_URL` | optional. A push-monitor URL (Uptime Kuma style, such as `https://status.example.com/api/push/TOKEN?status=up`). Treat it as a secret |
| `ACCESS_FORM_URL` | optional. Full https URL of the external forms service that receives access requests (for example `https://forms.example.com/f/desk`). Unset turns `/request-access` off |
| `TURNSTILE_SITE_KEY` | public Turnstile site key for that page. Needed when the forms service checks for a human; without it every request is refused |

## 2. Set up

`sudo deploy/server-setup.sh you@example.com` makes the database, starts the app, makes the
org and account (first run only).

Then in Cloudflare turn **Email Address Obfuscation** off (it injects a script the app's security policy blocks).

Email needs `MG_DOMAIN`, `MG_KEY` and `MG_FROM` in `.env`; without all three it is off. It also carries "Forgot password?" and the account email change.

## 3. Check

- `https://desk.example.com/health` answers, and signing in works.
- `docker compose logs web` shows no errors.
- Make a token on the Tokens page and connect Claude Code:
  `claude mcp add --transport http desk https://desk.example.com/mcp --header "Authorization: Bearer YOUR_TOKEN"`

## 4. Backups and restore test

Backups run nightly at 03:40. A failure is logged as an error. If `BACKUP_HEARTBEAT_URL` is set, the app sends one GET to it after each *successful* backup and nothing after a failed or missed one, so set the monitor to alert when no ping arrives for about 26 hours (a dead-man's switch). A ping that fails is logged without the URL. Unset means no ping. The next morning:

1. `docker compose logs web | grep -i backup` shows `database backed up`.
2. Download the newest `backups/desk-*.dump` from R2.
3. `scripts/restore-test.sh FILE`, compare the row counts, then delete the file.

Kept: every backup for 30 days, one a week to 6 months, one a month to 7 years.

## Update

Pull the new bundle, then `docker compose up -d --build`. Migrations run on start.

## Member limit

An owner can invite people until the org has 5, counting pending invites (needs email set up). To raise one org's limit, run this against the app's database:

```sql
UPDATE orgs SET member_limit = 10 WHERE id = '<org id>';
```
