-- breaking: no
-- transaction: yes
--
-- Sharing.RecordedBy: who recorded a sharing (the login subject or a source's
-- own identity, and the display name at the time).
--
-- Only adds columns, each NOT NULL with a default of ''. Existing rows are
-- backfilled with '' by that default: before this migration nobody recorded
-- who recorded, and '' is how the library reads "unknown".
--
-- Old builds keep working: they never name these columns, so their inserts get
-- the default. What they do lose is the value itself: an old build that saves
-- a document rewrites its sharings and so resets that document's recorded_by_*
-- columns to ''. That is data the old build does not know, not data it has
-- handled wrongly, so this migration is not breaking.

ALTER TABLE sharings
    ADD COLUMN recorded_by_subject text NOT NULL DEFAULT '',
    ADD COLUMN recorded_by_name    text NOT NULL DEFAULT '';
