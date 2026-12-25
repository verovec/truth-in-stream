"use client";

import { type FormEvent, type ReactNode, useState } from "react";
import { useAppI18n } from "@/components/i18n/app-i18n";
import type { CorrectClaim } from "@/hooks/use-claim-corrections";
import type { LiveClaim } from "@/lib/live/claims";
import { CLAIM_VERDICTS, type ClaimVerdict } from "@/lib/live/frames";
import { MAX_REASON_LENGTH } from "@/lib/video/corrections";
import { SMALL_BUTTON_CLASS } from "./live-row-classes";

const FIELD_CLASS =
  "w-full rounded-md border border-black/10 bg-white px-2 py-1 text-xs text-ink focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-bleu-flag dark:border-white/15 dark:bg-night dark:text-paper dark:focus-visible:outline-paper/60";

type CorrectionDraft = {
  verdict: ClaimVerdict | "";
  reason: string;
  sourceUrl: string;
};

// initialDraft starts from the human's earlier decision when there is one. It
// proposes nothing from the pipeline: the admin states their own verdict.
function initialDraft(claim: LiveClaim): CorrectionDraft {
  if (claim.source !== "human") {
    return { verdict: "", reason: "", sourceUrl: "" };
  }
  return {
    verdict: claim.verdict ?? "",
    reason: claim.rationale ?? "",
    sourceUrl: claim.sourceUrl ?? "",
  };
}

export function ClaimCorrectionForm({
  claim,
  onCorrect,
  onClose,
}: {
  claim: LiveClaim;
  onCorrect: CorrectClaim;
  onClose: () => void;
}) {
  const { t } = useAppI18n();
  const [draft, setDraft] = useState(() => initialDraft(claim));
  const [saveState, setSaveState] = useState<"idle" | "saving" | "failed">("idle");
  const saving = saveState === "saving";
  const copy = t.claimCorrection.form;

  const save = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const { verdict, reason, sourceUrl } = draft;
    if (verdict === "") {
      return;
    }
    setSaveState("saving");
    try {
      await onCorrect({ claimText: claim.text, verdict, reason, sourceUrl });
      onClose();
    } catch {
      setSaveState("failed");
    }
  };

  return (
    <form
      onSubmit={(event) => void save(event)}
      aria-label={copy.aria}
      className="flex w-full flex-col gap-2"
    >
      <p className="text-[11px] text-ink/60 dark:text-paper/60">
        {copy.reach}
      </p>
      <DraftFields draft={draft} onChange={setDraft} />
      {saveState === "failed" ? (
        <p role="alert" className="text-xs text-rouge dark:text-rose-300">
          {copy.failed}
        </p>
      ) : null}
      <div className="flex gap-2">
        <button type="submit" disabled={saving} className={SMALL_BUTTON_CLASS}>
          {saving ? copy.saving : copy.save}
        </button>
        <button
          type="button"
          onClick={onClose}
          disabled={saving}
          className={SMALL_BUTTON_CLASS}
        >
          {copy.cancel}
        </button>
      </div>
    </form>
  );
}

function DraftFields({
  draft,
  onChange,
}: {
  draft: CorrectionDraft;
  onChange: (draft: CorrectionDraft) => void;
}) {
  const { t } = useAppI18n();
  const copy = t.claimCorrection.form;
  const sourceIsOptional = draft.verdict === "unverifiable";
  return (
    <>
      <LabelledField label={copy.verdict}>
        <VerdictSelect
          verdict={draft.verdict}
          onChange={(verdict) => onChange({ ...draft, verdict })}
        />
      </LabelledField>
      <LabelledField label={copy.reason}>
        <textarea
          required
          rows={3}
          maxLength={MAX_REASON_LENGTH}
          value={draft.reason}
          onChange={(event) => onChange({ ...draft, reason: event.target.value })}
          // Trimmed so that "required" also refuses a blank reason.
          onBlur={() => onChange({ ...draft, reason: draft.reason.trim() })}
          className={FIELD_CLASS}
        />
      </LabelledField>
      <LabelledField label={sourceIsOptional ? copy.optionalSource : copy.source}>
        <input
          type="url"
          pattern="https?://.+"
          placeholder="https://"
          required={!sourceIsOptional}
          value={draft.sourceUrl}
          onChange={(event) => onChange({ ...draft, sourceUrl: event.target.value })}
          className={FIELD_CLASS}
        />
      </LabelledField>
    </>
  );
}

function LabelledField({
  label,
  children,
}: {
  label: string;
  children: ReactNode;
}) {
  return (
    <label className="flex flex-col gap-1 text-[11px] font-medium text-ink/70 dark:text-paper/70">
      {label}
      {children}
    </label>
  );
}

function VerdictSelect({
  verdict,
  onChange,
}: {
  verdict: ClaimVerdict | "";
  onChange: (verdict: ClaimVerdict) => void;
}) {
  const { t } = useAppI18n();
  return (
    <select
      required
      value={verdict}
      onChange={(event) => onChange(event.target.value as ClaimVerdict)}
      className={FIELD_CLASS}
    >
      <option value="" disabled>
        {t.claimCorrection.form.chooseVerdict}
      </option>
      {CLAIM_VERDICTS.map((option) => (
        <option key={option} value={option}>
          {t.claims.verdicts[option]}
        </option>
      ))}
    </select>
  );
}
