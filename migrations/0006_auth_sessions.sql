-- breaking: no
-- transaction: yes
--
-- Login sessions, so that a restart does not log everybody out and a second
-- server can answer for the same people (internal/auth.SessionStore).
--
-- Only adds a table and its two indexes: old builds never name it and keep
-- working (they keep their sessions in memory, as before). The table is new
-- and empty, so the indexes are built at once and hold no lock worth the name.
--
-- What is stored, and what deliberately is not:
--   id_hash        SHA-256 of the session id. The id itself is the cookie, so
--                  whoever can read this table must not be able to log in with
--                  it: the id is never stored, only compared by its hash.
--   refresh_token  AES-256-GCM sealed (12 byte nonce, then ciphertext and tag),
--                  tied to its row. The key is not in the database; with the
--                  wrong key the row reads as "no such session".
--   subject, name, groups   who the session is for. Needed in clear to sign a
--                  person out (DeleteBySubject) and to answer from groups
--                  without a decryption per request. They are what the
--                  identity provider already told us, not secrets.
--   expires_at     the absolute end of the session. Rows past it are deleted
--                  by the store as sessions are created (auth_sessions_expires
--                  makes that a short index scan), and are never read.

CREATE TABLE auth_sessions (
    id_hash       bytea       PRIMARY KEY CHECK (octet_length(id_hash) = 32),
    subject       text        NOT NULL,
    name          text        NOT NULL,
    groups        text[]      NOT NULL,
    refresh_token bytea       NOT NULL,
    claims_at     timestamptz NOT NULL,
    expires_at    timestamptz NOT NULL
);

CREATE INDEX auth_sessions_subject ON auth_sessions (subject);
CREATE INDEX auth_sessions_expires ON auth_sessions (expires_at);
