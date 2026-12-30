# Gaia

A Telegram bot that helps a household keep up with watering and pruning. Every
morning it tells the group which plants to check, and anyone in the group records
the care with a tap. The bot speaks Brazilian Portuguese.

It is one Go binary with a SQLite file. It polls Telegram, so it needs no domain,
no HTTPS and no open port.

## Set up the bot

1. Talk to `@BotFather`, send `/newbot` and keep the token.
2. Create a group with everyone in it and add the bot. Leave its privacy mode on.
3. Copy `.env.example` to `.env`, fill in `TELEGRAM_TOKEN` and start the bot
   ([locally](#run-locally) or [on Fly.io](#deploy-to-flyio)). Until the group and
   the users are set, it only answers `/id`.
4. Have each person send `/id` in the group. Put the chat ID in `TELEGRAM_CHAT_ID`
   and the user IDs, separated by commas, in `ALLOWED_USER_IDS`. Restart the bot.
5. Send `/ajuda` for the commands. If a plant was watered after the dates in
   `seed/plants.json`, record it with `/regar`.

## Settings

| Variable | Default | |
|---|---|---|
| `TELEGRAM_TOKEN` | required | |
| `TELEGRAM_CHAT_ID` | | The group; everyone else is ignored |
| `ALLOWED_USER_IDS` | | For example `111,222` |
| `REMINDER_TIME` | `08:00` | São Paulo time, before 21:00 |
| `DB_PATH` | `./plants.db` | `/data/plants.db` in the container |

## Run locally

```bash
set -a && . ./.env && set +a && go run ./cmd/bot
```

With Docker:

```bash
docker build -t gaia . && docker run --rm --env-file .env -v plants:/data gaia
```

Telegram allows one poller per token, so stop the local bot before starting the
deployed one.

## Deploy to Fly.io

Install [flyctl](https://fly.io/docs/flyctl/install/) and sign in with
`fly auth login`. Pick an app name and write it in `fly.toml`.

The organization needs a card or bought credit. On welcome credit, Fly.io stops every
Machine after 5 minutes, and one with no public service, like this bot, stays stopped.

```bash
fly apps create your-app-name
```

```bash
grep '=.' .env | fly secrets import
```

```bash
fly deploy --ha=false
```

The first deploy creates the volume. `--ha=false` keeps it to one Machine; a second
one would have its own database and compete for the updates.

After changing `.env`, run `grep '=.' .env | fly secrets import` again. It restarts the bot.
`fly logs` shows what it is doing.

### Deploy from GitHub

`.github/workflows/ci.yml` tests every pull request and every push to `main`, then
deploys `main` if the tests pass. It needs a token limited to this app, which expires
after a year:

```bash
fly tokens create deploy --name github-actions --expiry 8760h | gh secret set FLY_API_TOKEN
```

### Back up the database

Fly.io takes a daily snapshot of the volume and keeps it for 14 days. To download a
copy, let SQLite write a consistent one first, because the live file may have
recent changes in a separate journal:

```bash
fly ssh console -C "sqlite3 /data/plants.db '.backup /data/backup.db'"
```

```bash
fly ssh sftp get /data/backup.db
```

```bash
fly ssh console -C "rm /data/backup.db"
```

## Development

```bash
go vet ./... && go test -race ./...
```

| Package | |
|---|---|
| `internal/plant` | Dates and care rules, with no I/O |
| `internal/care` | What the household can do |
| `internal/storage` | SQLite, migrations and seed |
| `internal/telegram` | Commands, buttons and texts |
| `internal/reminder` | The daily message |

To change the schema, add a numbered file to `internal/storage/migrations`. Never
edit one that has been deployed.

### Choices worth knowing

- The reminder asks people to check the soil, not to water. Watering moist soil rots
  the roots.
- A message's buttons say which plants it shows, so old messages keep working after
  a restart. Each tap redraws the message from the database.
- Recording a pruning older than the last one only adds it to the history.
- A new plant starts from one of four watering profiles, each with its days and its soil
  tip. They are a table in `internal/telegram/registration.go`; `/intervalo` and `/dica`
  adjust each plant.
- A registration expires 10 minutes after its last answer, and a restart drops it.
- The container starts as root only to take ownership of the volume, then runs as an
  unprivileged user.
- The token is removed from every log line.

### If the bot goes quiet

Telegram gives a group a new ID when it becomes a supergroup, which can happen after
changing its settings. Clear `TELEGRAM_CHAT_ID`, restart, send `/id` and set the new one.
On Fly.io, clear it with `fly secrets unset TELEGRAM_CHAT_ID`.
