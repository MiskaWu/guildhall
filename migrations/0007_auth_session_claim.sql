-- breaking: no
-- transaction: yes
--
-- Who is re-checking a session with the identity provider right now
-- (auth.SessionStore.Claim). Providers often replace the refresh token on every
-- use and refuse the old one at once, so two servers that both use the same
-- token let the second be refused, and the session is then signed out. A server
-- takes the session by setting claimed_until; another may take it only when
-- that time has passed.
--
-- Only adds a nullable column: existing rows are unclaimed (NULL), and a build
-- from before this migration never names it, so it keeps working. What it
-- lacks is the end of a claim at Update: a session such a build updates keeps
-- its claim until claimed_until, at most the time the claimer asked for. That
-- is a delay in the next re-check by another server, not wrong data, so this
-- migration is not breaking.

ALTER TABLE auth_sessions ADD COLUMN claimed_until timestamptz;
