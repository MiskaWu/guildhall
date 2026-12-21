-- breaking: no
-- transaction: yes
--
-- A search signature per version, replacing the trigram index on versions.hay.
--
-- Why. A search for a word has to decide which versions hold it. An index over
-- all versions (versions_hay_trgm, migration 0005) names the versions that may
-- hold the word, hidden ones included, and the database then reads each one's
-- text to confirm: how long that takes depends on the text of versions the
-- viewer may not see, and so tells the viewer something about them (measured:
-- 27 ms against 9 ms when a 7.5 MiB hidden version held the word's trigrams).
-- Now a search first works out which versions a visible sharing pins, and only
-- then looks at those: at their signature, a small bitmap of the three-byte
-- windows of the text, and only for a term too short to have one, at the text.
-- internal/store/signature.go describes the signature.
--
-- sig is written with the version, by the application, and is NULL for the
-- versions that exist now and for any written by a build older than this
-- migration: a search treats NULL as "look at the text", still only for
-- versions a visible sharing pins, so such a version is found, only slower.
-- Nothing in this migration reads or rewrites the text.
--
-- Old builds keep working: they never name sig, and their searches still use
-- hay, which stays; without the index their searches read versions instead of
-- looking them up, so they are slower, not wrong. This migration is not
-- breaking. pg_trgm, created by 0004, is no longer used by any build from this
-- one on; it is left installed.

ALTER TABLE versions ADD COLUMN sig bytea;

DROP INDEX IF EXISTS versions_hay_trgm;
