# Accuracy against published fact-checks

`make media-check` compares the verdicts the app gave on a real debate with the fact-checks the
media published on the same debate. It answers a question `make eval` cannot: `make eval` scores
retrieval and recorded model answers on invented cases, so it does not measure real verdicts.

## The reference debate

`stack/backend/internal/eval/testdata/media/presidentielle-2022.json` holds the 33 statements of
the Macron - Le Pen debate of 20 April 2022 that AFP Factuel and RTBF rated, with each outlet's
wording and link. The app should find 18 of them credible and 11 disputed. The media did not settle
the other 4, or disagree on them, so they are left out of the score.

## Run it

1. Import a full recording of the debate in the backoffice and analyse it
   ([pre-analysis](video-preanalysis.md)). The run lasts as long as the video and needs the
   transcription, embedding and LLM keys.
2. Name the speakers ([speaker naming](speaker-naming.md)): a statement is only paired with a claim
   of the same person. Use the names of the reference file, or just the surnames, without
   a title such as "Mme". The report warns about a speaker no claim is named after.
3. Save the analysis with an admin token, obtained as in the
   [pre-analysis runbook](video-preanalysis.md#end-to-end-verification-runbook), with
   `DEBUG_FACT_CHECK=true` in `.env` when the backend starts. Any other response hides the evidence
   behind the verdicts, and the command refuses it.

   ```bash
   curl -sSf -H "Authorization: Bearer $TOKEN" \
     "http://localhost:8080/api/videos/<video-id>/analysis" > /tmp/debate.json
   make media-check ANALYSIS=/tmp/debate.json
   ```

4. Read the pairs listed under the figures. Each claim is shown in the app's words, then as it was
   said: a statement is paired with the claim closest to it in either form. On the sentences of the
   2022 debate used to set the threshold, 18 of the 21 checked statements are found from the
   speaker's words, and 7 of the 10 that the app's own claims repeat. None is paired wrongly there,
   by a small margin: a slightly lower threshold pairs "la taxe carbone a fait augmenter le prix de
   l'essence" with "vous avez fait le choix de mettre en place la taxe carbone". Look for:
   - **a claim that says the opposite** ("a baissé" for "a augmenté"): pairing compares words, and
     such a pair inverts the result;
   - **a claim about another figure, year or subject** on the same topic, which happens mostly when
     the app missed the statement itself;
   - **a statement without a matching claim**: the app may have missed it, or the media may have
     reworded it too much to be recognised. Look for it in the last list, which holds the claims
     left alone, some because their voice has no name, or not the one of the reference;
   - **a statement left undecided**, when the speaker said it twice and the app decided the other
     time;
   - **a claim paired with several statements**, which counts for each.

5. Correct the pairs in a JSON file, with `""` for a statement no claim repeats, and run again:

   ```bash
   echo '{"voile-seul-pays": "<claim id>", "tva-energie": ""}' > /tmp/pairs.json
   make media-check ANALYSIS=/tmp/debate.json PAIRS=/tmp/pairs.json
   ```

   Claim ids are reused by every analysis, so this file is only valid for the analysis it was
   written for. The report marks its pairs "pairing set by hand".

## Read the result

Two figures matter:

- **All verdicts**: how often the app agrees with the media, among the statements it decided. Read it
  with the number of statements without a matching claim or left undecided: an app that rarely
  decides can agree often.
- **Not citing the curated corpus or these outlets**: the same figure without the verdicts that may
  repeat the media's own answer. It is the closest to the app's own judgment.

Each comes with the score to beat, that of **always answering credible**: the media rated most of
these statements true.

Keep in mind:

- **A debate gives few statements**, so two runs a few statements apart are not really different. Look
  at the statements that changed before calling one better.
- **Another outlet's fact-check** found by web search counts as the app's own work. Look for it in the
  `cites` lines.
- **Analyse the whole debate.** Pairing gives less weight to words that many claims use, so a short
  extract pairs badly.
- **The app looks for evidence published up to today.** A figure that was right in 2022 can be judged
  against a later one, which lowers the agreement.

## Add a debate

Write another file in the same format and pass it with `REFERENCE=<absolute path>`. Keep every
statement the outlet rated, including those the app gets wrong. The accepted ratings are listed in
`stack/backend/internal/eval/media_reference.go`.
