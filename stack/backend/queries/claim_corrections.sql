-- name: ListClaimCorrections :many
SELECT video_id, claim_key, claim_text, verdict, reason, source_url, created_at
FROM claim_corrections
WHERE video_id = $1
ORDER BY created_at, claim_key;

-- name: SaveClaimCorrection :exec
-- One correction per claim: correcting it again replaces the previous one.
INSERT INTO claim_corrections (video_id, claim_key, claim_text, verdict, reason, source_url)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (video_id, claim_key) DO UPDATE
    SET claim_text = EXCLUDED.claim_text,
        verdict    = EXCLUDED.verdict,
        reason     = EXCLUDED.reason,
        source_url = EXCLUDED.source_url;

-- name: DeleteClaimCorrection :exec
DELETE FROM claim_corrections
WHERE video_id = $1
  AND claim_key = $2;
