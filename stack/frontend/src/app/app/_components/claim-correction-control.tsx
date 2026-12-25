"use client";

import { useId, useRef, useState } from "react";
import { useAppI18n } from "@/components/i18n/app-i18n";
import type { CorrectClaim } from "@/hooks/use-claim-corrections";
import type { LiveClaim } from "@/lib/live/claims";
import { ClaimCorrectionForm } from "./claim-correction-form";
import { SMALL_BUTTON_CLASS } from "./live-row-classes";

// The claim's text is shown because one statement can hold several claims.
export function ClaimCorrectionControl({
  claim,
  onCorrect,
}: {
  claim: LiveClaim;
  onCorrect: CorrectClaim;
}) {
  const { t } = useAppI18n();
  const [open, setOpen] = useState(false);
  const claimTextId = useId();
  const control = useRef<HTMLDivElement>(null);
  const openButton = useRef<HTMLButtonElement>(null);
  // A save can end while the admin is already typing elsewhere: leave the focus there.
  const close = () => {
    const focused = document.activeElement;
    if (focused === document.body || control.current?.contains(focused)) {
      openButton.current?.focus();
    }
    setOpen(false);
  };
  return (
    <div
      ref={control}
      className="mt-2 flex flex-col items-start gap-2 border-t border-black/10 pt-2 dark:border-white/10"
    >
      <p id={claimTextId} className="text-xs text-ink dark:text-paper">
        {claim.text}
      </p>
      <button
        ref={openButton}
        type="button"
        onClick={() => setOpen(true)}
        aria-describedby={claimTextId}
        className={SMALL_BUTTON_CLASS}
      >
        {t.claimCorrection.open}
      </button>
      {open ? (
        <ClaimCorrectionForm claim={claim} onCorrect={onCorrect} onClose={close} />
      ) : null}
    </div>
  );
}
