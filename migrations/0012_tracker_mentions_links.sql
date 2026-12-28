-- breaking: no
-- transaction: yes
--
-- Team Tracker: mentions of people in comments and notes, and linked tickets.
--
-- A build from before this reads and writes on as before. What it does not
-- know is kept where it does not look, and beside it something it does know:
-- an event of a kind it cannot show has the nearest one it can in kind (an
-- edit without changes) and the real one in newer_kind; a notice of a mention
-- has the reason it would have had without one, and mentioned says the rest.
-- That is why the CHECKs on kind and reason stay as they are. Rows it writes
-- get the defaults, which are what it means.

ALTER TABLE tracker_events
    ADD COLUMN newer_kind text   NOT NULL DEFAULT '' CHECK (newer_kind IN ('', 'linked', 'unlinked')),
    ADD COLUMN mentions   jsonb  NOT NULL DEFAULT '[]',  -- [{"At": 0, "Len": 3, "Person": "subject"}], in characters of note
    ADD COLUMN link       bigint REFERENCES tracker_tickets (id) ON DELETE SET NULL; -- the other ticket when linked or unlinked

ALTER TABLE tracker_notices
    ADD COLUMN mentioned boolean NOT NULL DEFAULT false;

-- Each pair once, the lower number first.
CREATE TABLE tracker_links (
    a bigint NOT NULL REFERENCES tracker_tickets (id) ON DELETE CASCADE,
    b bigint NOT NULL REFERENCES tracker_tickets (id) ON DELETE CASCADE,
    PRIMARY KEY (a, b),
    CHECK (a < b)
);

CREATE INDEX tracker_links_b ON tracker_links (b);
