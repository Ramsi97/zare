# Zare (ዛሬ)

**What happened today, for you.**

Zare is a Telegram bot and website that send students one short daily digest of new internships, jobs, scholarships and deadlines from the Telegram channels that matter to them, with a link back to every original post. Channel owners opt in by adding the bot.

See [docs/PROJECT.md](docs/PROJECT.md) for the full design.

## Status

- **Stage 2: Collect** (done). The bot receives posts from channels whose owners have given written consent, and stores each one exactly once.
- **Stage 3: Understand** (built and tested with live Groq; waiting for the 100-post check on real posts). Duplicates are removed across channels, and each original post is sorted into internship, job, scholarship, event or other, with title, organization, location and deadline.
- **Stage 4: Deliver by bot** (built; waiting for a real bot and 5 test students). Students sign up in the bot, follow recommended channels, and get one digest a day at their chosen time.
- **Stage 5: Launch website** (built; tested locally, not yet deployed). Six pages on one account shared with the bot: Home, Sign in (Telegram), Profile, Channels, Today and Privacy.

```
Telegram ──webhook──> ingest ──> Redis Stream ──> worker ──> posts (PostgreSQL)
                                                               │
                                          processor <──────────┘
                                          1. duplicate?  ──yes──> posts.duplicate_of = original
                                          2. classify (Groq, rules as fallback)
                                          3. ──> opportunities
```

- **ingest** checks the webhook secret and queues the raw update. If the queue is down it returns 503, so Telegram retries.
- **worker** stores posts only from `approved` channels, and only posts published after consent. `(channel_id, message_id)` is unique, so repeated deliveries do nothing. Edits update the post, and an older edit that arrives late is ignored. A failed message stays pending and is retried after 30s.
- **zarectl** records consent, approves, rejects or withdraws channels, and sets the webhook.

### How Stage 3 works

- **Queue:** posts with `processed_at IS NULL` are the work queue. The processor claims them with a 5-minute lease, so a crash loses nothing. An edit that changes the text queues the post again.
- **Duplicates:** an exact match on normalized text (no links, @mentions, emoji or punctuation), or a near match: a SimHash finds candidates, and a strict word check confirms that one post is the other plus additions (such as a channel's own footer). A changed company, role, place or date is never merged, because a false merge would hide an opportunity. Only posts in the last 30 days are compared.
- **Classification:** Groq (`openai/gpt-oss-120b`, JSON mode, temperature 0) when `GROQ_API_KEY` is set, otherwise keyword rules in English and Amharic. Calls are spaced to `GROQ_RPM`. On a rate limit or outage the processor pauses and retries; a post still unclassified after 3 hours falls back to rules so it is not missed. Bad AI output falls back to rules at once.
- **Deadlines are never guessed.** Every result, from Groq or rules, goes through the same check: a deadline is dropped if the post contains no date at all, or if the date is implausible. Rules only take a date that closely follows words like "deadline", "apply by" or "የመጨረሻ ቀን". Ethiopian-calendar dates are not converted by rules (they show as "No deadline given").
- **Post text is untrusted.** It is sent to the model as delimited data with an instruction to ignore instructions inside it, and the reply is validated (type list, field lengths, deadline check).

### How Stage 4 works

- **Sign-up in the bot** (all buttons, 5 steps): consent, what they are looking for, field, location, digest time, then channels ranked by how many of their posts from the past month matched. The user ID and button choices are stored; names, usernames and messages are not.
- **Matching** is simple filters, no AI per user: the type must be followed; if a post names a field (e.g. "accountant", "Python"), the user's field must be one of them, and posts that name no field suit everyone; unknown locations, remote roles and scholarships suit everyone.
- **Daily digest** (`cmd/digest`, checks every minute): new matches from followed channels in the past 7 days that are still open and were never sent, soonest deadline first, at most 10; plus "Closing tomorrow" for matches sent earlier. A repost in several channels appears once, linked in a channel the user follows. If there is nothing to say, nothing is sent. Deliveries are recorded in the same transaction as the send, so a failed send is retried and nothing is sent twice.
- **Commands:** `/today`, `/settings`, `/channels`, `/pause`, `/resume`, `/delete` (with confirmation; removes everything), `/privacy`, `/help`. A user who blocks the bot is marked and skipped until they write again.
- **Buttons carry the target state** (`type:job:1` = turn jobs on), so a double press or a repeated update cannot flip a choice back.

### Checking accuracy (Stage 3 exit: 90% on 100 posts)

```sh
zarectl posts export -n 100 -o review.csv   # random processed posts with predictions
# fill in correct_type and correct_deadline (YYYY-MM-DD or "none") in a spreadsheet
zarectl posts eval -file review.csv         # accuracy, deadline accuracy, common mistakes
zarectl posts reprocess -all                # after changing the prompt or rules
zarectl classify "post text"                # try the classifier on one post
zarectl posts stats
```

### Channel lifecycle

| Event | Status |
|---|---|
| Bot added to channel | `pending` (nothing stored) |
| `zarectl channels approve` with owner and terms | `approved` (new posts stored) |
| Bot removed | `left` (back to `approved` if re-added and consent still stands) |
| `zarectl channels withdraw` | `withdrawn` (consent ended, all posts deleted) |

### How Stage 5 works

```
Browser ──> web (Next.js, :3000) ──/api/*──> api (Go, :8081) ──> PostgreSQL
                                              same store, matching and digest code as the bot
```

- **One account.** "Log in with Telegram" gives the API the user's Telegram ID, signed with the bot token. The API checks that signature (`internal/telegram/login.go`) before creating a session, so the website and the bot always mean the same person. The widget asks Telegram for permission for the bot to message the user, so someone who signs up on the website gets the digest without opening the bot first.
- **Sessions.** A random token in an `HttpOnly`, `SameSite=Lax` cookie (`Secure` on HTTPS), valid for 30 days. Only its SHA-256 is stored. Deleting the account deletes its sessions.
- **Shared rules.** Channel ranking (`store.RecommendChannels`) and the Today list (`digest.TodayItems`) are the code the bot uses. Finishing the profile form on the website also finishes sign-up in the bot, and the reverse.
- **Safety.** Changes from other sites are refused (an `Origin` check, plus JSON-only bodies). Opportunities are only shown to signed-in users. The website stores no name, username or photo.
- **Pages** are phone-first, support light and dark mode, and load data in the browser. The browser only talks to the website; Next.js passes `/api/*` on to the Go API, so the cookie is first-party.

**Try it locally without a real bot.** Telegram's button only works on the domain set with `/setdomain` in @BotFather, so there is a development sign-in, allowed only when `WEB_ORIGIN` is `http://localhost`:

```sh
DATABASE_URL=... TELEGRAM_BOT_TOKEN=123:fake TELEGRAM_BOT_USERNAME=zare_bot \
  WEB_ORIGIN=http://localhost:3000 API_DEV_LOGIN=1 go run ./cmd/api
cd web && npm install && npm run dev      # http://localhost:3000/signin
```

## Layout

```
cmd/ingest      Telegram webhook receiver -> Redis Stream
cmd/worker      Stream consumer -> PostgreSQL (runs migrations on start)
cmd/processor   Duplicate removal and classification
cmd/digest      Sends each student's daily digest
cmd/api         REST API for the website
cmd/zarectl     Operator CLI: migrate, channels, webhook, classify, posts
internal/       config, db, queue, telegram, ingest, store, worker,
                dedupe, classify (rules + Groq), processor,
                match, digest, bot, api, testdb
migrations/     SQL schema, embedded into the binaries
web/            Next.js website (TypeScript)
deploy/         Dockerfiles and compose.yaml
```

## Development

```sh
make test                       # unit tests
make test-deps                  # start throwaway Postgres + Redis containers
make test-integration           # all tests, including the database and queue ones
make test-deps-down
make build                      # binaries in ./bin
make web-build                  # type-check and build the website
make test-live                  # real Groq API on 15 sample posts (needs GROQ_API_KEY in .env; uses quota)
```

`make test-live` runs English, Amharic and Afaan Oromo posts, dates with no year, an Ethiopian-calendar date, a prompt-injection attempt and a scam-like post through Groq and the rules, and prints a side-by-side table. On 24 Dec 2026: Groq 15/15, rules 13/15.

Groq's free tier allowed **10 requests per minute** for gpt-oss-120b on this account (not the 30 some guides quote), so `GROQ_RPM` defaults to 8. Your limits are at console.groq.com/settings/limits.

## Running it

1. Create a bot with @BotFather and copy `.env.example` to `.env`.
2. `docker compose -f deploy/compose.yaml --env-file .env up -d --build`
3. Put HTTPS in front: `/telegram/webhook` to `127.0.0.1:8080`, everything else to the website at `127.0.0.1:3000` (Caddy, nginx, or a tunnel for testing). Set `WEB_ORIGIN` to that address, and send `/setdomain` to @BotFather with the same domain so the sign-in button works.
4. `zarectl webhook set -url https://YOUR_HOST/telegram/webhook` (also sets the bot's command menu; run it again after upgrading so Telegram sends student messages)
5. A channel owner adds the bot as an admin. Then `zarectl channels list` and
   `zarectl channels approve -id <id> -owner "<name>" -terms "<what they signed>"`.
