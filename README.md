# Zare (ዛሬ)

**What happened today, for you.**

Zare is a Telegram bot and website that send students one short daily digest of new internships, jobs, scholarships and deadlines from the Telegram channels that matter to them, with a link back to every original post. Channel owners opt in by adding the bot.

See [docs/PROJECT.md](docs/PROJECT.md) for the full design.

## Status

**Stage 2: Collect.** The bot receives posts from channels whose owners have given written consent, and stores each one exactly once.

```
Telegram ──webhook──> ingest ──XADD──> Redis Stream ──XREADGROUP──> worker ──> PostgreSQL
```

- **ingest** checks the webhook secret and queues the raw update. If the queue is down it returns 503, so Telegram retries.
- **worker** stores posts only from `approved` channels, and only posts published after consent. `(channel_id, message_id)` is unique, so repeated deliveries do nothing. Edits update the post, and an older edit that arrives late is ignored. A failed message stays pending and is retried after 30s.
- **zarectl** records consent, approves, rejects or withdraws channels, and sets the webhook.

### Channel lifecycle

| Event | Status |
|---|---|
| Bot added to channel | `pending` (nothing stored) |
| `zarectl channels approve` with owner and terms | `approved` (new posts stored) |
| Bot removed | `left` (back to `approved` if re-added and consent still stands) |
| `zarectl channels withdraw` | `withdrawn` (consent ended, all posts deleted) |

## Layout

```
cmd/ingest      Telegram webhook receiver -> Redis Stream
cmd/worker      Stream consumer -> PostgreSQL (runs migrations on start)
cmd/zarectl     Operator CLI: migrate, channels, webhook
internal/       config, db, queue, telegram, ingest, store, worker
migrations/     SQL schema, embedded into the binaries
deploy/         Dockerfile and compose.yaml
```

## Development

```sh
make test                       # unit tests
make test-deps                  # start throwaway Postgres + Redis containers
make test-integration           # all tests, including the database and queue ones
make test-deps-down
make build                      # binaries in ./bin
```

## Running it

1. Create a bot with @BotFather and copy `.env.example` to `.env`.
2. `docker compose -f deploy/compose.yaml --env-file .env up -d --build`
3. Put HTTPS in front of `127.0.0.1:8080` (Caddy, nginx, or a tunnel for testing).
4. `zarectl webhook set -url https://YOUR_HOST/telegram/webhook`
5. A channel owner adds the bot as an admin. Then `zarectl channels list` and
   `zarectl channels approve -id <id> -owner "<name>" -terms "<what they signed>"`.
