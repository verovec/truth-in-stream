import { afterEach, describe, expect, test, vi } from "vitest";
import { ApiError } from "@/lib/http";
import { json, stubBackend } from "@/test/fact-check";
import {
  correctClaim,
  withdrawClaimCorrection,
} from "./corrections";

const noContent = () => new Response(null, { status: 204 });

afterEach(() => {
  vi.restoreAllMocks();
});

describe("claim corrections client", () => {
  test("sends the human verdict with the text of the claim", async () => {
    const fetchSpy = stubBackend([
      {
        match: (url, init) =>
          url.endsWith("/api/videos/vid%2F1/corrections") &&
          init?.method === "PUT",
        responses: [noContent],
      },
    ]);

    await correctClaim("vid/1", {
      claimText: "a claim",
      verdict: "credible",
      reason: "INSEE confirms it",
      sourceUrl: "https://insee.fr/x",
    });

    expect(JSON.parse(String(fetchSpy.mock.calls[0][1]?.body))).toEqual({
      claim_text: "a claim",
      verdict: "credible",
      reason: "INSEE confirms it",
      source_url: "https://insee.fr/x",
    });
  });

  test("withdraws a correction by its claim key", async () => {
    const fetchSpy = stubBackend([
      {
        match: (url, init) =>
          url.endsWith("/api/videos/vid-1/corrections/abc") &&
          init?.method === "DELETE",
        responses: [noContent],
      },
    ]);
    await withdrawClaimCorrection("vid-1", "abc");
    expect(fetchSpy).toHaveBeenCalledTimes(1);
  });

  test("surfaces a refusal with the backend's status and message", async () => {
    stubBackend([
      { match: () => true, responses: [json(404, { error: "unknown claim" })] },
    ]);
    await expect(
      correctClaim("vid-1", { claimText: "gone", verdict: "unverifiable", reason: "x", sourceUrl: "" }),
    ).rejects.toEqual(new ApiError("unknown claim", 404));
  });
});
