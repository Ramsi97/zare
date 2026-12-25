-- Stage 4 (Deliver by bot): students, what they follow, and what was sent.
--
-- Only what matching needs is stored: the Telegram user ID (which is also
-- the private chat ID), choices made with buttons, and delivery history.
-- No names, usernames, phone numbers or message text.

CREATE TABLE users (
    id             BIGSERIAL PRIMARY KEY,
    telegram_id    BIGINT      NOT NULL UNIQUE,
    language       TEXT        NOT NULL DEFAULT 'en',
    digest_hour    SMALLINT    NOT NULL DEFAULT 8 CHECK (digest_hour BETWEEN 0 AND 23),
    timezone       TEXT        NOT NULL DEFAULT 'Africa/Addis_Ababa',
    -- consent -> types -> field -> location -> time -> channels -> done
    step           TEXT        NOT NULL DEFAULT 'consent',
    consent_at     TIMESTAMPTZ,
    paused         BOOLEAN     NOT NULL DEFAULT false,
    blocked_at     TIMESTAMPTZ,          -- user blocked the bot; stop sending
    last_digest_on DATE,                 -- local date of the last digest run
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- A user's goals ("projects" in the design), e.g. backend internships in
-- Addis Ababa. The bot creates one; the website will allow more.
CREATE TABLE interests (
    id         BIGSERIAL PRIMARY KEY,
    user_id    BIGINT      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       TEXT        NOT NULL DEFAULT 'My goals',
    types      TEXT[]      NOT NULL DEFAULT '{}',  -- internship, job, scholarship, event
    field      TEXT        NOT NULL DEFAULT 'any', -- see internal/match fields
    location   TEXT        NOT NULL DEFAULT 'any', -- see internal/match locations
    keywords   TEXT[]      NOT NULL DEFAULT '{}',  -- extra words; used by the website later
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX interests_user_idx ON interests (user_id);

CREATE TABLE subscriptions (
    user_id    BIGINT      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    channel_id BIGINT      NOT NULL REFERENCES channels (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, channel_id)
);

CREATE INDEX subscriptions_channel_idx ON subscriptions (channel_id);

-- One row per opportunity sent to a user, so nothing is sent twice.
CREATE TABLE deliveries (
    user_id        BIGINT      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    opportunity_id BIGINT      NOT NULL REFERENCES opportunities (id) ON DELETE CASCADE,
    digest_date    DATE        NOT NULL,
    sent_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, opportunity_id)
);

CREATE INDEX deliveries_user_date_idx ON deliveries (user_id, digest_date);
