# desk

A feedback and task board. People using your apps send bugs and ideas; they land
in an inbox next to your own to-dos.

## Run it locally

Needs Go 1.26, Docker and `templ` (`go install github.com/a-h/templ/cmd/templ@v0.3.977`).

```
cp .env.example .env          # set DB_PASSWORD, TIMEZONE, APP_BASE_URL
make docker-run               # local Postgres
org=$(go run ./cmd/createorg -name "Personal")
go run ./cmd/createuser -email you@example.com -org "$org" -role owner
make run
```

Pages show times in the browser's time zone. `TIMEZONE` is used for MCP, backups and
a browser that hasn't sent its zone yet.

There is no signup. `createuser -org <id> -join` adds an existing account to another org.

## Connect an app

Add a project on the Projects page and copy its three `DESK_` values into the app's
`.env`. The app sends a signed-in user to `/f/<project>/enter?t=<token>`; the token
is sealed as in `internal/sender`.

## Claude Code

To connect Claude or ChatGPT, add a custom connector with your organization's own address, shown under Settings: `https://<your host>/mcp/o/<org id>`. Each organization has its own, so you can add one connector per organization; name each after it. It sends you to the app to log in and approve it; tick "Allow changes" there to let it write. Only an org owner can connect one, and it reaches that organization only. The plain `/mcp` address still works; there the organization is picked on the consent page. Connected apps are listed, and disconnected, under Settings. This needs HTTPS and `APP_BASE_URL` set to the public address.

Make a token on Settings > API tokens, then:

```
claude mcp add --transport http desk http://localhost:8094/mcp --header "Authorization: Bearer YOUR_TOKEN"
```
