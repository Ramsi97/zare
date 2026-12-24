# Zare (ዛሬ)

**What happened today, for you.**

*"Zare" means "today" in Amharic. Draft of 24 December 2026.*

## 1. The idea

Zare is a website and Telegram bot that tell students what happened today in the channels that matter to them: new internships, jobs, scholarships and deadlines.

Channel owners agree to take part and add the bot. The user says what they are looking for. The system recommends channels, sorts new posts, and creates one short daily digest with a link to every original post. Users get it in Telegram and can browse, search and track everything on the website.

**Example digest**

> **Zare for you: 3 internships, 1 scholarship**
> 1. Backend intern, Addis Ababa. Apply by 30 Dec. [Original post]
> 2. Go developer intern, remote. No deadline given. [Original post]
> 3. IT support intern, Adama. Apply by 5 Jan. [Original post]
>
> **Closing tomorrow:** Master's scholarship. [Original post]

## 2. The problem

- Opportunities are spread across many channels.
- The same post is often repeated in several of them.
- Good posts get buried, and deadlines are missed.
- Telegram can summarize one long post, but that does not tell a user what matters to them across many channels.

These are assumptions until tested with real students (see section 11).

## 3. Who it is for

| Group | What they get |
|---|---|
| **Students and new graduates** (first users) | Relevant opportunities in one message, with deadline reminders |
| **Channel owners** | New readers, links back to their posts, and simple statistics |
| **Employers** (later) | A way to reach suitable students |

## 4. How it works

1. A channel owner gives permission and adds the bot as an admin with minimal rights.
2. The bot receives each new post automatically. No scraping is needed.
3. The system removes duplicates, labels the post, and extracts details such as role, location and deadline.
4. The user signs up on the website or in the bot, then sets a profile: field, level, location, language and interests.
5. The system recommends matching channels from the approved list.
6. The user receives a daily digest in Telegram at a time they choose.
7. The website shows the same digest, plus past opportunities, filters and saved items.

### Website and bot: who does what

Both use the same account, data and backend. A change in one appears in the other.

| Task | Website | Bot |
|---|---|---|
| Explain the project and sign up | Main place | Yes |
| Set profile and interests | Full form | Quick questions |
| Daily digest | "Today" page | Main place |
| Reminders and alerts | Settings only | Main place |
| Browse, filter and search | Main place | Later, simple search |
| Track applications | Full board | Quick buttons |
| Collect channel posts | No | Yes, as channel admin |
| Channel owner tools | Main place | Adding the bot only |

### Website pages

| Page | Purpose | When |
|---|---|---|
| Home | Explains the project, with a sample digest | Version 1 |
| Sign in | Sign in with Telegram, so web and bot accounts match | Version 1 |
| Profile and interests | Set goals, language and digest time; delete account | Version 1 |
| Channels | Recommended channels; follow or unfollow | Version 1 |
| Today | Today's matches with links to original posts | Version 1 |
| Privacy | What is stored and why | Version 1 |
| Explore | Search and filter by type, location and deadline | Next |
| My applications | Saved, applied, interview, result | Next |
| Owner dashboard | Permission, statistics, leave the project | Next |
| Admin | Approve channels, correct wrong labels | Simple version first |

## 5. Features

### Version 1: must have

- Website with the version 1 pages listed in section 4
- One account shared by the website and bot
- User profile with "projects", meaning goals to follow, such as "backend internship in Addis Ababa"
- Channel recommendations from the approved list
- Sorting into internship, job, scholarship, event or other
- Duplicate removal across channels
- Daily digest in Telegram and on the website, with links to original posts
- Pause, change interests, and delete my data

### Best features to add next

In priority order:

| # | Feature | Why it helps | Effort |
|---|---|---|---|
| 1 | **Deadline reminders** | Saves users from missing an opportunity; a strong reason to stay | Low |
| 2 | **Save and track:** saved, applied, interview, result | Turns a news bot into a tool people return to | Low |
| 3 | **"Not relevant" button** | Improves matching without complex AI | Low |
| 4 | **Instant alerts** for very strong matches | Useful when places fill quickly | Low |
| 5 | **Scam warnings**, such as a post asking for payment to apply | Builds trust | Medium |
| 6 | **Amharic, Afaan Oromo and English digests** | Could set the project apart; needs quality testing | Medium |
| 7 | **Owner statistics:** clicks sent to each channel | Gives owners a reason to join | Medium |
| 8 | **Search and questions**, such as "any Go internships this week?" | Finds older posts | Medium |

### Leave for later

- CV matching: useful, but CVs contain sensitive personal data
- Telegram Mini App and native mobile apps: a mobile-friendly website covers this need
- General news: too broad, and harder to summarize accurately
- Group chat summaries: every member's consent becomes a problem

## 6. Architecture

```
Approved channels
      |
      v
Telegram bot (webhook)
      |
      v
Ingestion service (Go) --> Redis Streams --> Processing worker
                                             - remove duplicates
                                             - classify
                                             - extract details
                                                   |
                                                   v
                                               PostgreSQL
                                                   |
                         +-------------------------+
                         v                         v
                 Digest scheduler             Go API
                         |                         |
                         v                         v
                  User's Telegram chat          Website
```

| Part | Choice | Reason |
|---|---|---|
| Services | Go | Fits the project and your learning goals |
| Website | Next.js with TypeScript | Good for public pages and signed-in pages; you already use TypeScript |
| API | Go REST API | One set of rules for both website and bot |
| Queue | Redis Streams | Posts are not lost if a worker stops, when persistence is on |
| Database | PostgreSQL | Stores the data and handles early search |
| AI | One provider behind an interface | Easy to replace or compare |
| Deployment | Docker Compose on one server | Enough for the first version |

**Design rules**

- Keep business rules in the backend, not in the website or bot.
- Check Telegram sign-in data on the server before creating a session.
- Design the website for phones first.
- Start as one codebase with separate processes, not many microservices.
- Process each post once and reuse the result for every user.
- Match with simple filters first; use AI only for labelling and extraction.
- Handle repeated Telegram updates safely, so a post is never saved twice.
- If a deadline is not in the post, show "No deadline given". Never guess.

## 7. Main data

| Table | Key fields |
|---|---|
| `channels` | Telegram ID, name, topics, language, status |
| `channel_consents` | channel, owner, what was agreed, date, date withdrawn |
| `posts` | channel, message ID, text, date, duplicate group |
| `opportunities` | post, type, title, organization, location, deadline, confidence |
| `users` | Telegram ID, language, level, location, digest time |
| `interests` | user, type, keywords, location |
| `subscriptions` | user, channel |
| `deliveries` | user, opportunity, date sent |
| `user_actions` | user, opportunity, saved / applied / not relevant |

Channel ID and message ID together must be unique in `posts`.

## 8. Permission and privacy

**From each channel owner, in writing**

- Storing new posts
- AI processing and summaries, naming the AI service
- Showing summaries with a link back, both in the bot and on the website
- Whether summaries may appear on public pages, or only to signed-in users
- The right to stop and have their data deleted

**For users**

- Ask only for what matching needs.
- Explain what is stored and get clear consent.
- Encrypt stored data and support deletion from both the website and bot.
- Show opportunities only to signed-in users until owners agree to public pages.

**Never do**

- Scrape channels that have not agreed
- Collect member lists, comments or private messages
- Train AI models on Telegram data

Telegram's rules on AI and channel content are strict and leave some cases unclear. Ask Telegram to confirm this owner-consent model before a public launch.

## 9. Risks

| Risk | Response |
|---|---|
| Owners say no | Contact 15-20 before building much; offer links and statistics |
| Telegram objects to AI use | Ask early; keep a version that works with rules and no AI |
| Wrong summary or deadline | Always link the original; show unknown fields as unknown |
| AI costs grow | Process each post once; skip posts that rules can sort |
| Website and bot together take too long | Build the bot digest first, then the six small website pages |
| Weak local-language results | Test on real posts before promising support |
| Bot cannot see old or deleted posts | Build from the join date; expire old items; remove on request |

## 10. How it could earn money later

- Clearly labelled featured posts from employers
- Premium features, such as more tracked goals
- Paid statistics for large channels

Keep basic student use free. Never let payment change a match without a label. Any paid use must be covered by the owners' permission.

## 11. Plan

| Stage | Work | Move on when |
|---|---|---|
| **1. Test the idea** | Contact 15-20 owners; send handmade digests to 5 students | 5 owners agree and 3 students want more |
| **2. Collect** | Bot receives and stores posts from 5 channels | A week passes with no lost or repeated posts |
| **3. Understand** | Sorting, extraction, duplicate removal | At least 90% correct on 100 hand-checked posts |
| **4. Deliver by bot** | Profiles, recommendations, daily digest | 5 test students get it daily for a week |
| **5. Launch website** | The six version 1 pages, with shared accounts | 20 students are using the project |
| **6. Improve** | Reminders, tracking, "not relevant" button, search, owner dashboard | Users still open it after 4 weeks |

The numbers are starting targets. Adjust them as you learn.

## 12. How to measure success

- Users still active after 4 weeks
- Share of digest items opened
- Visitors who sign up, and users who connect both website and bot
- Share marked "not relevant"
- Applications users report making
- Channels that join, and channels that leave

## 13. Open decisions

- [x] Project name: Zare
- [ ] Website domain and bot username (check that both are free)
- [ ] Decide how to stand apart from similar names already in use: Ethiopia Zare (news website) and Abyssinia Zare (news app)
- [ ] First 20 channels to contact
- [ ] Which AI provider to use
- [ ] How long to keep posts
- [ ] Which language to support first
