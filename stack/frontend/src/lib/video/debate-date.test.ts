import { afterEach, describe, expect, test, vi } from "vitest";
import { ApiError } from "@/lib/http";
import { en } from "@/lib/i18n/dictionaries/en";
import { fr } from "@/lib/i18n/dictionaries/fr";
import { json, stubBackend } from "@/test/fact-check";
import { describeDebateDate, saveDebateDate } from "./debate-date";

afterEach(() => {
  vi.restoreAllMocks();
});

test("describeDebateDate names the day in the reader's language", () => {
  expect(describeDebateDate("2022-04-20", fr.app, "fr")).toContain("20 avril 2022");
  expect(describeDebateDate("2022-04-20", en.app, "en")).toContain("April 20, 2022");
});

describe("saveDebateDate", () => {
  const debateDateRoute = (status: number, body: unknown) => ({
    match: (url: string) => url.endsWith("/api/videos/vid-1/debate-date"),
    responses: [json(status, body)],
  });

  test.each(["2022-04-20", ""])("sends %j", async (debateDate) => {
    const fetchMock = stubBackend([debateDateRoute(200, {})]);

    await saveDebateDate("vid-1", debateDate);

    const [, request] = fetchMock.mock.calls[0];
    expect(request?.method).toBe("PUT");
    expect(JSON.parse(String(request?.body))).toEqual({ debate_date: debateDate });
  });

  test("throws the backend's error", async () => {
    stubBackend([debateDateRoute(403, { error: "forbidden" })]);
    await expect(saveDebateDate("vid-1", "2022-04-20")).rejects.toBeInstanceOf(ApiError);
  });
});
