-- Stage 2 (Collect): channels that agreed to take part, their consent, and their posts.
-- Later stages add opportunities, users, interests, subscriptions, deliveries and user_actions.

CREATE TABLE channels (
    id            BIGSERIAL PRIMARY KEY,
    telegram_id   BIGINT      NOT NULL UNIQUE,
    title         TEXT        NOT NULL DEFAULT '',
    username      TEXT,
    topics        TEXT[]      NOT NULL DEFAULT '{}',
    language      TEXT,
    -- pending:   bot was added, waiting for written consent
    -- approved:  consent recorded; posts are stored
    -- rejected:  admin declined the channel
    -- withdrawn: owner withdrew consent; posts deleted
    -- left:      bot was removed from the channel
    status        TEXT        NOT NULL DEFAULT 'pending'
                  CHECK (status IN ('pending', 'approved', 'rejected', 'withdrawn', 'left')),
    bot_joined_at TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE channel_consents (
    id                BIGSERIAL PRIMARY KEY,
    channel_id        BIGINT      NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    owner_name        TEXT        NOT NULL,
    owner_telegram_id BIGINT,
    terms             TEXT        NOT NULL,  -- what was agreed, verbatim or a reference to the signed text
    ai_provider       TEXT,                  -- AI service named in the agreement
    public_pages      BOOLEAN     NOT NULL DEFAULT false,
    agreed_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    withdrawn_at      TIMESTAMPTZ
);

CREATE INDEX channel_consents_channel_idx ON channel_consents (channel_id);

CREATE TABLE posts (
    id          BIGSERIAL PRIMARY KEY,
    channel_id  BIGINT      NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    message_id  BIGINT      NOT NULL,
    text        TEXT        NOT NULL,
    posted_at   TIMESTAMPTZ NOT NULL,
    edited_at   TIMESTAMPTZ,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (channel_id, message_id)
);

CREATE INDEX posts_posted_at_idx ON posts (posted_at DESC);
