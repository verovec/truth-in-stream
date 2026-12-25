-- Human corrections of the verdicts of an analysed video. The stored analysis
-- (video_analyses.events) stays immutable: a correction is applied on top of it
-- at read time, so the pipeline's verdict is never lost.
--
-- claim_key is a hash of the claim's text (domain.ClaimKey).
CREATE TABLE claim_corrections (
    video_id   uuid        NOT NULL REFERENCES videos (id) ON DELETE CASCADE,
    claim_key  text        NOT NULL,
    claim_text text        NOT NULL,
    verdict    text        NOT NULL
        CHECK (verdict IN ('credible', 'disputed', 'unverifiable')),
    reason     text        NOT NULL,
    source_url text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (video_id, claim_key)
);
