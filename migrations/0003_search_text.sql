-- breaking: no
-- transaction: yes
--
-- Search text computed once, when a version is written.
--
-- versions.hay is what a search term is looked for in: the document ID, title,
-- author, file name and body of a version, joined by single spaces, with the
-- letters A-Z lower-cased and the four non-ASCII runes whose case folding
-- reaches an ASCII letter (U+0130 -> i, U+0131 -> i, U+017F -> s, U+212A -> k)
-- replaced by that letter. Before, every search did this to every sharing's
-- version again, and the document order needed a sort of the whole table.
--
-- It is a generated column, so the database keeps it in step with the text
-- columns whoever writes them, old builds included, and existing rows are
-- backfilled by this migration. That backfill rewrites the table, which takes
-- an exclusive lock on versions for as long as it runs: apply it in a quiet
-- moment on a large store. Expect it to need about the size of the text again
-- in disk space.
--
-- documents_id_c lets Candidates read documents in byte order of the ID and
-- stop at its batch size.

DO $$
BEGIN
    IF current_setting('server_encoding') <> 'UTF8' THEN
        RAISE EXCEPTION 'database encoding is %, Guildhall needs UTF8', current_setting('server_encoding');
    END IF;
END $$;

-- lower(... COLLATE "C") lower-cases A-Z and nothing else whatever the
-- database's locale; replace() then takes care of the four runes. This is
-- identical, character for character, to translate() with the same mapping
-- (checked over every code point), and about 20 times faster to compute:
-- writing an 8 MiB text took 2.9 s with translate and 0.8 s like this.
ALTER TABLE versions
    ADD COLUMN hay text GENERATED ALWAYS AS (
        replace(replace(replace(replace(
            lower((doc || ' ' || title || ' ' || author || ' ' || name || ' ' || body) COLLATE "C"),
            U&'\0130', 'i'), U&'\0131', 'i'), U&'\017F', 's'), U&'\212A', 'k')
    ) STORED;

CREATE INDEX documents_id_c ON documents (id COLLATE "C");
