"use client";

import { useState } from "react";
import { useAppI18n } from "@/components/i18n/app-i18n";
import type { ClaimCorrectionActions } from "@/hooks/use-claim-corrections";
import { formatTemplate } from "@/lib/i18n/text";
import type { ListedCorrection } from "@/lib/video/corrections";
import { SMALL_BUTTON_CLASS, SOURCE_LINK_CLASS } from "./live-row-classes";

// This panel is the only place that shows a correction whose claim is absent from
// the current analysis.
export function ClaimCorrectionsPanel({
  corrections,
  withdraw,
}: {
  corrections: ListedCorrection[];
  withdraw: ClaimCorrectionActions["withdraw"];
}) {
  const { t } = useAppI18n();
  const copy = t.claimCorrection.panel;
  return (
    <section
      aria-label={copy.heading}
      className="flex w-full flex-col gap-3 rounded-2xl border border-black/10 bg-white px-4 py-3 dark:border-white/10 dark:bg-white/5"
    >
      <h2 className="text-sm font-semibold uppercase tracking-wide text-ink/60 dark:text-paper/60">
        {copy.heading}
      </h2>
      <p className="text-xs text-ink/60 dark:text-paper/60">{copy.hint}</p>
      {corrections.length > 0 ? (
        <ul className="flex flex-col divide-y divide-black/5 dark:divide-white/10">
          {corrections.map((correction) => (
            <li
              key={correction.claimKey}
              className="flex items-start justify-between gap-3 py-2 first:pt-0 last:pb-0"
            >
              <CorrectionDetails correction={correction} />
              <WithdrawButton
                claimText={correction.claimText}
                onWithdraw={() => withdraw(correction.claimKey)}
              />
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  );
}

function CorrectionDetails({ correction }: { correction: ListedCorrection }) {
  const { t } = useAppI18n();
  return (
    <div className="flex min-w-0 flex-col gap-1 text-xs text-ink/70 dark:text-paper/70">
      <p className="text-sm text-ink dark:text-paper">{correction.claimText}</p>
      <p className="font-semibold">{t.claims.verdicts[correction.verdict]}</p>
      <p className="whitespace-pre-line">{correction.reason}</p>
      {correction.sourceUrl !== "" ? (
        <a
          href={correction.sourceUrl}
          target="_blank"
          rel="noopener noreferrer"
          className={`${SOURCE_LINK_CLASS} break-all`}
        >
          {correction.sourceUrl}
        </a>
      ) : null}
      {correction.applied ? null : (
        <p className="text-verdict-flag dark:text-amber-300">
          {t.claimCorrection.panel.notApplied}
        </p>
      )}
    </div>
  );
}

function WithdrawButton({
  claimText,
  onWithdraw,
}: {
  claimText: string;
  onWithdraw: () => Promise<void>;
}) {
  const { t } = useAppI18n();
  const copy = t.claimCorrection.panel;
  const [state, setState] = useState<"idle" | "withdrawing" | "failed">("idle");

  const withdraw = async () => {
    setState("withdrawing");
    try {
      await onWithdraw();
      setState("idle");
    } catch {
      setState("failed");
    }
  };

  return (
    <div className="flex shrink-0 flex-col items-end gap-1">
      <button
        type="button"
        onClick={() => void withdraw()}
        disabled={state === "withdrawing"}
        aria-label={formatTemplate(copy.withdrawAria, { claim: claimText })}
        className={SMALL_BUTTON_CLASS}
      >
        {copy.withdraw}
      </button>
      {state === "failed" ? (
        <p role="alert" className="text-xs text-rouge dark:text-rose-300">
          {copy.withdrawFailed}
        </p>
      ) : null}
    </div>
  );
}
