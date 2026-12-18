-- Knowledge: documents, their retained versions (with the original bytes) and
-- the sharings pinned to a version. The Repository holds no rules, so the only
-- constraints here are the ones that keep the aggregate self-consistent.

CREATE TABLE documents (
    id       text    PRIMARY KEY,
    rev      bigint  NOT NULL CHECK (rev >= 1),
    epoch    bigint  NOT NULL CHECK (epoch >= 0),
    allowed  boolean NOT NULL,
    missing  boolean NOT NULL,
    restored boolean NOT NULL,
    checked  timestamptz            -- NULL: never checked
);

CREATE TABLE versions (
    doc      text        NOT NULL REFERENCES documents (id) ON DELETE CASCADE,
    n        integer     NOT NULL CHECK (n >= 1),
    digest   text        NOT NULL,
    title    text        NOT NULL,
    author   text        NOT NULL,
    name     text        NOT NULL,
    body     text        NOT NULL,  -- searchable text; Version.Text
    captured timestamptz NOT NULL,
    raw      bytea       NOT NULL,  -- original bytes, written once with the version
    PRIMARY KEY (doc, n)
);

CREATE TABLE sharings (
    doc       text        NOT NULL,
    pos       integer     NOT NULL CHECK (pos >= 0),  -- keeps Document.Sharings order
    grp       text        NOT NULL,
    source    text        NOT NULL,
    channel   text        NOT NULL,
    shared_by text        NOT NULL,
    shared_on text        NOT NULL,                   -- YYYY-MM-DD, compared as text
    url       text        NOT NULL,
    version   integer     NOT NULL,
    recorded  timestamptz NOT NULL,
    PRIMARY KEY (doc, pos),
    FOREIGN KEY (doc, version) REFERENCES versions (doc, n) ON DELETE CASCADE
);

CREATE INDEX sharings_grp_shared_on ON sharings (grp, shared_on);
