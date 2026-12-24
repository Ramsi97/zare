-- Stage 3 (Understand): duplicate removal, classification and extraction.

-- Processing state on posts. The processor claims rows where processed_at
-- IS NULL and next_attempt_at has passed; an edit resets processed_at and
-- bumps text_version so a result computed from old text is never saved.
ALTER TABLE posts
    ADD COLUMN text_version     INT         NOT NULL DEFAULT 1,
    ADD COLUMN content_hash     TEXT,                 -- sha256 of normalized text
    ADD COLUMN simhash          BIGINT,               -- 64-bit fingerprint for near-duplicates
    ADD COLUMN duplicate_of     BIGINT      REFERENCES posts (id) ON DELETE SET NULL,
    ADD COLUMN processed_at     TIMESTAMPTZ,
    ADD COLUMN process_attempts INT         NOT NULL DEFAULT 0,
    ADD COLUMN process_error    TEXT,
    ADD COLUMN next_attempt_at  TIMESTAMPTZ NOT NULL DEFAULT now();

CREATE INDEX posts_unprocessed_idx ON posts (next_attempt_at) WHERE processed_at IS NULL;
CREATE INDEX posts_content_hash_idx ON posts (content_hash) WHERE duplicate_of IS NULL;
CREATE INDEX posts_duplicate_of_idx ON posts (duplicate_of);

-- One result per original (non-duplicate) post. Duplicates point at the
-- original through posts.duplicate_of and reuse its opportunity.
CREATE TABLE opportunities (
    id           BIGSERIAL PRIMARY KEY,
    post_id      BIGINT      NOT NULL UNIQUE REFERENCES posts (id) ON DELETE CASCADE,
    type         TEXT        NOT NULL
                 CHECK (type IN ('internship', 'job', 'scholarship', 'event', 'other')),
    title        TEXT        NOT NULL DEFAULT '',
    organization TEXT,
    location     TEXT,
    deadline     DATE,                  -- NULL means "No deadline given"; never guessed
    confidence   REAL        NOT NULL CHECK (confidence BETWEEN 0 AND 1),
    classifier   TEXT        NOT NULL,  -- e.g. "rules" or "groq:openai/gpt-oss-120b"
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX opportunities_type_deadline_idx ON opportunities (type, deadline);
