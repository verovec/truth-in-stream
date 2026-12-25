// Typed client for the claim correction API (stack/backend
// internal/handler/claim_corrections.go). Every call is admin-gated there. The
// list of corrections arrives embedded in the analysis read.
import { API_BASE, toApiError } from "@/lib/http";
import type { ClaimVerdict } from "@/lib/live/frames";

// MAX_REASON_LENGTH mirrors the backend's limit.
export const MAX_REASON_LENGTH = 1000;

// ClaimCorrection is a human's verdict on the claim that reads claimText.
// sourceUrl may be empty only for an unverifiable verdict.
export type ClaimCorrection = {
  claimText: string;
  verdict: ClaimVerdict;
  reason: string;
  sourceUrl: string;
};

// ListedCorrection is a stored correction. applied is false when no claim of the
// current analysis has its text.
export type ListedCorrection = ClaimCorrection & {
  claimKey: string;
  applied: boolean;
};

export type ListedCorrectionWire = {
  claim_key: string;
  claim_text: string;
  verdict: ClaimVerdict;
  reason: string;
  source_url: string;
  applied: boolean;
};

export function toListedCorrection(wire: ListedCorrectionWire): ListedCorrection {
  return {
    claimKey: wire.claim_key,
    claimText: wire.claim_text,
    verdict: wire.verdict,
    reason: wire.reason,
    sourceUrl: wire.source_url,
    applied: wire.applied,
  };
}

export async function correctClaim(
  videoId: string,
  correction: ClaimCorrection,
): Promise<void> {
  await request(correctionsPath(videoId), {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      claim_text: correction.claimText,
      verdict: correction.verdict,
      reason: correction.reason,
      source_url: correction.sourceUrl,
    }),
  });
}

export async function withdrawClaimCorrection(
  videoId: string,
  claimKey: string,
): Promise<void> {
  await request(`${correctionsPath(videoId)}/${encodeURIComponent(claimKey)}`, {
    method: "DELETE",
  });
}

function correctionsPath(videoId: string): string {
  return `/api/videos/${encodeURIComponent(videoId)}/corrections`;
}

async function request(path: string, init: RequestInit): Promise<void> {
  const response = await fetch(`${API_BASE}${path}`, init);
  if (!response.ok) {
    throw await toApiError(response);
  }
}
