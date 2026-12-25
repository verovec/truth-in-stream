import { afterEach, describe, expect, test, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { fr } from "@/lib/i18n/dictionaries/fr";
import type { AnalysedLibraryVideo } from "@/lib/video/analysis";
import { json, stubBackend } from "@/test/fact-check";
import { DebateDateField } from "./debate-date-field";

const t = fr.app.debateDate;

const videoWithDebateDate = (debateDate: string | null): AnalysedLibraryVideo => ({
  id: "vid-1",
  title: "Le grand débat",
  status: "ready",
  kind: "sample",
  contentType: "video/mp4",
  sizeBytes: 0,
  createdAt: "2026-06-10T18:00:00Z",
  updatedAt: "2026-06-10T18:00:00Z",
  analysisStatus: "complete",
  analyzedAt: null,
  debateDate,
  durationMs: null,
});

const stubSave = (status: number) =>
  stubBackend([
    {
      match: (url) => url.endsWith("/api/videos/vid-1/debate-date"),
      responses: [json(status, {})],
    },
  ]);

afterEach(() => {
  vi.restoreAllMocks();
});

describe("DebateDateField", () => {
  test("offers to save only a changed date, then reports the save", async () => {
    stubSave(200);
    const onSaved = vi.fn();
    render(
      <DebateDateField
        video={videoWithDebateDate(null)}
        analysisIsOutdated={false}
        onSaved={onSaved}
      />,
    );
    expect(screen.queryByRole("button", { name: t.save })).not.toBeInTheDocument();

    fireEvent.change(screen.getByLabelText(t.label), {
      target: { value: "2022-04-20" },
    });
    fireEvent.click(screen.getByRole("button", { name: t.save }));

    await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
  });

  test("a failed save says so and keeps the typed date", async () => {
    stubSave(500);
    const onSaved = vi.fn();
    render(
      <DebateDateField
        video={videoWithDebateDate("2022-04-20")}
        analysisIsOutdated={false}
        onSaved={onSaved}
      />,
    );
    const dateInput = screen.getByLabelText(t.label);
    fireEvent.change(dateInput, { target: { value: "2017-05-03" } });
    fireEvent.click(screen.getByRole("button", { name: t.save }));

    expect(await screen.findByRole("alert")).toHaveTextContent(t.saveError);
    expect(dateInput).toHaveValue("2017-05-03");
    expect(onSaved).not.toHaveBeenCalled();
  });

  test.each([true, false])(
    "asks for a new analysis only when the stored one is outdated: %s",
    (analysisIsOutdated) => {
      render(
        <DebateDateField
          video={videoWithDebateDate("2022-04-20")}
          analysisIsOutdated={analysisIsOutdated}
          onSaved={vi.fn()}
        />,
      );
      expect(screen.queryByText(t.outdatedAnalysis) !== null).toBe(
        analysisIsOutdated,
      );
    },
  );
});
