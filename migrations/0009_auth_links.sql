-- breaking: no
-- transaction: yes
--
-- Which person an outside account (a Discord user) acts for, and the grant the
-- server uses to confirm that person before acting (internal/auth.LinkStore).
--
-- Only adds a table and its index: old builds never name it. What an old build
-- does not do is delete a person's links in -revoke-subject; after going back
-- to one, delete them by hand (DELETE FROM auth_links WHERE subject = ...).
-- An old build has no connector, so the links it leaves behind do nothing.
--
-- It is a table of its own, not rows of auth_sessions, on purpose: an outside
-- account's id is public, while a session's id is the cookie. In one table the
-- public id would be a way to log in.
--
--   account        the outside account's stable id; one account, one person.
--   handle         its name when it was linked, shown to its owner.
--   refresh_token  AES-256-GCM sealed as in auth_sessions, tied to its row,
--                  under a key derived for links. Not in clear anywhere.
--   the rest       as in auth_sessions (0006, 0007).

CREATE TABLE auth_links (
    account       text        PRIMARY KEY,
    handle        text        NOT NULL,
    linked_at     timestamptz NOT NULL,
    subject       text        NOT NULL,
    name          text        NOT NULL,
    groups        text[]      NOT NULL,
    refresh_token bytea       NOT NULL,
    claims_at     timestamptz NOT NULL,
    expires_at    timestamptz NOT NULL,
    claimed_until timestamptz
);

CREATE INDEX auth_links_subject ON auth_links (subject);
