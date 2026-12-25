-- "Debate day" mode: judge a video only against what was public before the day
-- of the debate. NULL means the mode is off for that video.
ALTER TABLE videos ADD COLUMN debate_date date;

-- The three functions below tell whether an evidence chunk was public before
-- debate_date, from what ingestion already stores. A chunk without a proven date
-- (Wikipedia, for example) yields NULL and is therefore excluded. Days are French
-- days, whatever the session time zone.

-- A statistic's published_at is the START of the period it measures, not the
-- day it came out. The intervals below cover that period plus a cautious
-- publication delay: 12 months for a yearly figure, 2 for a monthly one, 3 for
-- a quarterly one. chunk_index ends in 00 for a year, 01-12 for a month and
-- 21-24 for a quarter (domain.Datapoint.PeriodChunkIndex).
CREATE OR REPLACE FUNCTION statistic_known_before(
    debate_date  date,
    chunk_index  integer,
    published_at timestamptz
) RETURNS boolean
LANGUAGE sql STABLE PARALLEL SAFE
AS $$
    SELECT published_at AT TIME ZONE 'Europe/Paris' + CASE
        WHEN chunk_index % 100 = 0 THEN interval '24 months'
        WHEN chunk_index % 100 <= 12 THEN interval '3 months'
        ELSE interval '6 months'
    END < debate_date
$$;

-- A document is dated by its filing or entry into force, but its text also
-- carries what happened to it since. A dated outcome must precede the debate too,
-- and an undated one excludes the document. A document has a single outcome: an
-- answer for a question, a vote for an amendment, a state for a law.
CREATE OR REPLACE FUNCTION document_known_before(
    debate_date  date,
    published_at timestamptz,
    metadata     jsonb
) RETURNS boolean
LANGUAGE sql STABLE PARALLEL SAFE
AS $$
    SELECT published_at AT TIME ZONE 'Europe/Paris' < debate_date
        AND CASE
            -- The day a question was answered or an amendment voted on.
            WHEN metadata ?| ARRAY['date_reponse', 'date_sort'] THEN
                substring(
                    COALESCE(metadata ->> 'date_reponse', metadata ->> 'date_sort')
                    FROM '^\d{4}-\d{2}-\d{2}'
                ) < to_char(debate_date, 'YYYY-MM-DD')
            -- An amendment voted on, on an unknown day.
            WHEN metadata ? 'sort' THEN false
            -- A question answered on an unknown day.
            WHEN metadata @> '{"repondue": true}' THEN false
            -- A question closed without an answer. "En cours" means still open.
            WHEN metadata ->> 'statut' <> 'En cours' THEN false
            -- A law article replaced or repealed, now or later, on an unknown day.
            WHEN metadata ->> 'etat' <> 'VIGUEUR' THEN false
            ELSE true
        END
$$;

-- True when debate_date is NULL: the mode is off. Only a statistic has a chunk_index
-- made of a year and a period, so of 100000 or more. The function takes columns, not
-- the row, because a bulk load swaps in a new evidence_chunks table: a function on the
-- old row type would block the swap.
CREATE OR REPLACE FUNCTION evidence_known_before(
    debate_date  date,
    chunk_index  integer,
    published_at timestamptz,
    metadata     jsonb
) RETURNS boolean
LANGUAGE sql STABLE PARALLEL SAFE
AS $$
    SELECT debate_date IS NULL OR CASE
        WHEN chunk_index >= 100000 THEN
            statistic_known_before(debate_date, chunk_index, published_at)
        ELSE
            document_known_before(debate_date, published_at, metadata)
    END
$$;
