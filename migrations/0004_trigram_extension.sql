-- breaking: no
-- transaction: yes
--
-- pg_trgm, for the trigram index of the next migration. It is a contrib
-- extension that ships with PostgreSQL and the official images. Creating it
-- needs the CREATE privilege on the database (it is a trusted extension since
-- PostgreSQL 13), or a database administrator who has already run
-- "CREATE EXTENSION pg_trgm" in this database: then this statement does
-- nothing and needs no privilege.
--
-- It goes into schema public, which is on the default search_path; if it
-- lives in another schema, that schema must be on the connection's search_path
-- for the next migration to find gin_trgm_ops.
--
-- Old builds never name it, so it cannot get in their way.

CREATE EXTENSION IF NOT EXISTS pg_trgm SCHEMA public;
