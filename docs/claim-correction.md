# Claim correction

A human can replace the verdict the pipeline gave to a claim of an analysed video. Everyone then
reads the human's verdict, marked as such, with the reason and the source. The player also shows
the verdict it replaced.

The stored analysis is never rewritten. Corrections live in their own table
(`claim_corrections`) and are applied wherever the analysis is read: the player, the live replay,
the [recap](recap.md) and its PDF, the claim counters, the reliability score of each speaker and
the CSV export. Withdrawing a correction brings the pipeline's verdict back.

## Correcting a verdict

On a video whose [pre-analysis](video-preanalysis.md) is complete, an admin sees "Correct this
verdict" under each claim of the fact-check list. A correction needs:

| Field | Rule |
|-------|------|
| Verdict | Credible, disputed or unverifiable |
| Reason | Always required, at most 1000 characters |
| Source | An http(s) link, required unless the verdict is unverifiable |

Viewers see the credible, the disputed and the corrected claims in that list. An admin also sees
the claims the pipeline could not decide (unverifiable, not checked, failed), to correct them.

The "Human corrections" panel under the player lists every correction and withdraws them.

## What a correction applies to

A correction is attached to the wording of the claim, ignoring case and spacing, not to the
claim's id: ids are positions in the transcript and change with every analysis. So:

- a claim stated twice in the video in the same words is corrected in both places, including when
  two speakers say it;
- a correction survives a re-analysis when the new analysis extracts the same wording;
- otherwise it has no effect: the panel keeps it and says so;
- a correction written while a new analysis replaced the claim on screen is refused.

A human verdict drops the literal verdict and the manipulation flags of the claim: they described
the pipeline's judgement, not the human's. The player still shows them next to the initial verdict.

## API

| Endpoint | Access | Behaviour |
|----------|--------|-----------|
| `PUT /api/videos/{id}/corrections` | admin | Body `{"claim_text": "...", "verdict": "credible\|disputed\|unverifiable", "reason": "...", "source_url": "..."}`. Corrects the claim, or replaces its earlier correction. `204`; `400` invalid content; `404` no stored analysis, or none of its claims has this text. |
| `DELETE /api/videos/{id}/corrections/{claim_key}` | admin | Withdraws a correction. `204`, also when there is nothing left to withdraw. |

In [the analysis read](video-preanalysis.md#api), a correction is one more `claim_result` frame
with `"source": "human"`, after the pipeline's own: a claim's last result is its verdict. An admin
also receives the list, `"corrections": [{claim_key, claim_text, verdict, reason, source_url,
applied}]`, where `applied` is false when the current analysis no longer contains the claim.

The CSV export, a decision trace, likewise keeps the pipeline's row and adds the human's.

## Limits

- The app does not record which admin made a correction, and correcting a claim again replaces the
  earlier correction.
- Only stored analyses can be corrected: not a live session, a TV channel, or a
  [PDF document](pdf-fact-check.md).
- When the stored analysis cannot be read, the live replay falls back on the cached session, which
  carries no correction.
- The recap counts unverifiable statements without detailing them, corrected or not. The reason
  for such a correction is read in the player.
