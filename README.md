# Zare (ዛሬ)

**What happened today, for you.**

Zare is a Telegram bot and website that send students one short daily digest of new internships, jobs, scholarships and deadlines from the Telegram channels that matter to them — with a link back to every original post. Channel owners opt in by adding the bot.

See [docs/PROJECT.md](docs/PROJECT.md) for the full design.

## Status

Stage 2 — **Collect**: the bot receives and stores posts from approved channels.

## Layout

```
cmd/ingest     Telegram webhook receiver -> Redis Stream
cmd/worker     Stream consumer -> PostgreSQL
cmd/migrate    Applies database migrations
internal/      Shared packages (config, db, queue, telegram, ingest, store)
migrations/    SQL schema (embedded into binaries)
deploy/        Docker / Compose files
```
