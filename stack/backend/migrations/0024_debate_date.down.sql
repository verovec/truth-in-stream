DROP FUNCTION IF EXISTS evidence_known_before(date, integer, timestamptz, jsonb);
DROP FUNCTION IF EXISTS document_known_before(date, timestamptz, jsonb);
DROP FUNCTION IF EXISTS statistic_known_before(date, integer, timestamptz);
ALTER TABLE videos DROP COLUMN IF EXISTS debate_date;
