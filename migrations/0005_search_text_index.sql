-- breaking: no
-- transaction: no
--
-- A trigram index on versions.hay, so that looking for a word reads the few
-- versions that hold its trigrams instead of every version in the store.
-- Measured on 1,000 documents of 3 versions of 50 KB plus an 8 MiB document
-- shared 40 times: a search for a rare word took 0.6 to 1 s without it and
-- 6 to 150 ms with it; building it took 20 s and the table grew by 8 %.
-- It does not help words shorter than 3 characters, nor words that most
-- versions hold; those still read the versions, as before.
--
-- CONCURRENTLY: writes to versions are not blocked while it builds. That cannot
-- run in a transaction, so this file is one statement and may be run again.
-- If a run is interrupted PostgreSQL leaves an invalid index of this name:
-- drop it (DROP INDEX CONCURRENTLY versions_hay_trgm) before the next start;
-- see migrations/README.md.

CREATE INDEX CONCURRENTLY IF NOT EXISTS versions_hay_trgm ON versions USING gin (hay gin_trgm_ops);
