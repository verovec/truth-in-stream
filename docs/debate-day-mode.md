# Debate day mode

A debate should be judged on what could be known when it took place. An admin gives a video the
day of its debate; from then on its claims are checked only against information that was already
public **before that day**. Without a date, claims are checked against everything the platform
knows.

## Using it

1. In **Backoffice -> Videos**, set "Day of the debate" on the video and save.
2. Run or re-run the [pre-analysis](video-preanalysis.md). The date applies to the next analysis;
   a stored one keeps the date it was made with, and the row says when the two differ.
3. The player, the [recap](recap.md) and its PDF then say which day the verdicts rest on.

Clear the date the same way to go back to checking against everything.

A stored analysis stays readable in the player with its own date until a new analysis starts. It is
never exported, nor replayed in a live view, as if it had been made with the new date: exports answer
`404` until the video is analysed again with that date.

## API

| Endpoint | Access | Behaviour |
|----------|--------|-----------|
| `PUT /api/videos/{id}/debate-date` | admin | Body `{"debate_date": "2022-04-20"}`, or `""` to turn the mode off. Returns the video; `400` when the field is missing or is not a `YYYY-MM-DD` day between 1900 and today; `404` unknown video. |

`debate_date` is then present on the video, in the `engine` of its stored analysis, and on its
recap. It is omitted when the mode is off.

## What counts as known

The rule is the same everywhere: **strictly before the day of the debate, and only with a proven
date.** Undated evidence is left out, because nothing shows it existed at the time.

| Source | Date that must precede the debate |
|--------|-----------------------------------|
| Official statistics | End of the measured period plus an assumed publication delay: 12 months for a yearly figure, 3 for a quarterly one, 2 for a monthly one. |
| Parliamentary questions, amendments, debates | The document's date, and also that of its answer or vote when it has one. An outcome without a date excludes the document; a question still "En cours" at the Senate has no outcome. |
| Laws, declarations of interests, other dated documents | The date they carry: entry into force, publication (or filing when the publication date is missing). A law replaced or repealed, or about to be, is excluded, because the day this happens is not stored. |
| Curated political claims | The day the claim was checked. |
| Press and web search | The publication date returned by the source. The search itself is also restricted to earlier dates. |
| Any other evidence adapter | The `Date` of the evidence it returns, checked in one place by `service.Router`. A new source needs nothing more. |
| Wikipedia, curated general claims | Undated, so never used in this mode. One exception: with the verify path off and the precheck gate on, a curated claim can decide that a sentence is worth checking. It never supplies the verdict. |

A new corpus stored in `evidence_chunks` whose documents can change after their date, as a question
gets an answer, must add its rule to the SQL function `document_known_before`.

Verdict prompts also tell the model to reason as of that day.

## How it works

The date travels in the `context.Context` of an analysis (`domain.WithDebateDate`), set once where
the analysis starts: `VideoAnalyzer` for a stored run, the `withVideoDebateDate` handler for a live
session. The code that reads evidence asks for it with `domain.DebateDateFrom`; the zero date means
the mode is off. In SQL, the rule for stored evidence is the function `evidence_known_before`.
It works on the publication dates ingestion already stores. A statistic ingested before they
were stored has none and is left out until its next ingestion.

Cached verdicts are kept apart by date, so a verdict reached with today's knowledge is never reused
for a past debate.

## Limits

What may still let later information in:

- **Publication delays are assumed**, not read from the source. They are cautious, but a figure
  published later than assumed, such as a yearly one that took more than 12 months, may be used
  although it was not public yet.
- **Some documents carry an earlier date than their publication**: the filing for an amendment, or
  for a declaration of interests without a publication date (months before it can be read), the
  signature for a law found through the Senate, the sitting for a parliamentary debate.
- **Web dates have no time zone.** A page published in the last two hours before midnight in France
  may count as published the day before.
- **Only the latest version is stored.** A statistic revised after the debate, or a web page
  edited since, is shown with its current content.
- **The language model may remember later events.** The prompt forbids using them, but nothing can
  prove it obeyed. Verdicts still need evidence, and that evidence is filtered.

The two optional age settings still count from today, not from the debate: the weight that fades
with a source's age, and the maximum age of a curated political claim. Both are off by default.

What may be missed, so that more claims end up "unverifiable":

- **Wikipedia is left out.** Reading the article revision of the day would bring it back. With
  `FACTCHECK_VERIFY_PATH=false`, a sentence that only Wikipedia covers is not checked at all.
- **Live statistics APIs are usually excluded**: they only give the day the whole dataset was last
  updated. In this mode official figures come from the ingested corpus, and one published earlier
  than the assumed delay may be left out.
- **A large undated corpus can hide dated evidence.** The filtered vector search stops after 20,000
  candidates (`hnsw.max_scan_tuples`). When most of the nearest ones are undated Wikipedia passages,
  it may return fewer results than asked. A partial index on dated chunks would fix it.

PDF documents and live TV have no debate date. The `claim_checks` telemetry does not record it either:
leave these runs out when calibrating thresholds from that table.
