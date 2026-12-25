import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { type BackendRoute, json, stubBackend } from "@/test/fact-check";
import type { ClaimCorrection } from "@/lib/video/corrections";
import { useClaimCorrections } from "./use-claim-corrections";

const correction: ClaimCorrection = {
  claimText: "a claim",
  verdict: "unverifiable",
  reason: "no source covers it",
  sourceUrl: "",
};

const route = (method: string, path: string, response: () => Response): BackendRoute => ({
  match: (url, init) => init?.method === method && url.endsWith(path),
  responses: [response],
});
const noContent = () => new Response(null, { status: 204 });

function renderCorrections(videoId: string | null) {
  const reloadAnalysis = vi.fn();
  const { result } = renderHook(() => useClaimCorrections(videoId, reloadAnalysis));
  return { result, reloadAnalysis };
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe("useClaimCorrections", () => {
  test("gives nothing while there is no video to correct", () => {
    const { result } = renderCorrections(null);
    expect(result.current).toBeNull();
  });

  test("reloads the analysis once a correction is saved", async () => {
    stubBackend([route("PUT", "/api/videos/vid-1/corrections", noContent)]);
    const { result, reloadAnalysis } = renderCorrections("vid-1");
    await act(async () => result.current?.correct(correction));
    expect(reloadAnalysis).toHaveBeenCalledTimes(1);
  });

  test("reloads the analysis once a correction is withdrawn", async () => {
    stubBackend([route("DELETE", "/api/videos/vid-1/corrections/key-1", noContent)]);
    const { result, reloadAnalysis } = renderCorrections("vid-1");
    await act(async () => result.current?.withdraw("key-1"));
    expect(reloadAnalysis).toHaveBeenCalledTimes(1);
  });

  test("rejects and reloads nothing when the correction was refused", async () => {
    stubBackend([
      route("PUT", "/api/videos/vid-1/corrections", json(404, { error: "unknown claim" })),
    ]);
    const { result, reloadAnalysis } = renderCorrections("vid-1");
    await expect(result.current?.correct(correction)).rejects.toThrow("unknown claim");
    expect(reloadAnalysis).not.toHaveBeenCalled();
  });
});
