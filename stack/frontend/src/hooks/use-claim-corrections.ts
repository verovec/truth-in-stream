"use client";

import { useMemo } from "react";
import {
  type ClaimCorrection,
  correctClaim,
  withdrawClaimCorrection,
} from "@/lib/video/corrections";

// CorrectClaim records a human verdict. It rejects when it was not saved.
export type CorrectClaim = (correction: ClaimCorrection) => Promise<void>;

export type ClaimCorrectionActions = {
  correct: CorrectClaim;
  withdraw: (claimKey: string) => Promise<void>;
};

/**
 * Records and withdraws the human corrections of a video. The page reads both the
 * verdicts and the corrections from the analysis, so each change reloads it. Gives
 * null while there is no video to correct.
 */
export function useClaimCorrections(
  videoId: string | null,
  reloadAnalysis: () => void,
): ClaimCorrectionActions | null {
  return useMemo(() => {
    if (videoId === null) {
      return null;
    }
    return {
      correct: async (correction) => {
        await correctClaim(videoId, correction);
        reloadAnalysis();
      },
      withdraw: async (claimKey) => {
        await withdrawClaimCorrection(videoId, claimKey);
        reloadAnalysis();
      },
    };
  }, [videoId, reloadAnalysis]);
}
