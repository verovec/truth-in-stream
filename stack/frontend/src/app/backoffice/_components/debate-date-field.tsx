"use client";

import { useState, type FormEvent } from "react";
import { useAppI18n } from "@/components/i18n/app-i18n";
import type { AnalysedLibraryVideo } from "@/lib/video/analysis";
import { saveDebateDate } from "@/lib/video/debate-date";
import { secondaryButtonClass } from "./button-classes";

// The backend refuses an earlier date too.
const FIRST_DEBATE_DAY = "1900-01-01";

// DebateDateField lets an admin set or clear the day of a video's debate.
// analysisIsOutdated says that the stored analysis was made with another date.
export function DebateDateField({
  video,
  analysisIsOutdated,
  onSaved,
}: {
  video: AnalysedLibraryVideo;
  analysisIsOutdated: boolean;
  onSaved: () => void;
}) {
  const { t } = useAppI18n();
  const copy = t.debateDate;
  const savedDate = video.debateDate ?? "";
  const [draftDate, setDraftDate] = useState(savedDate);
  const [saving, setSaving] = useState(false);
  const [saveFailed, setSaveFailed] = useState(false);
  const [today] = useState(() => new Date().toISOString().slice(0, 10));

  const save = async (event: FormEvent) => {
    event.preventDefault();
    setSaving(true);
    setSaveFailed(false);
    try {
      await saveDebateDate(video.id, draftDate);
      onSaved();
    } catch {
      setSaveFailed(true);
    } finally {
      setSaving(false);
    }
  };

  return (
    <form
      onSubmit={save}
      className="flex flex-wrap items-center gap-2 text-xs text-ink/60 dark:text-paper/60"
    >
      <label className="flex items-center gap-2">
        {copy.label}
        <input
          type="date"
          min={FIRST_DEBATE_DAY}
          max={today}
          value={draftDate}
          onChange={(event) => setDraftDate(event.target.value)}
          className="rounded-md border border-black/10 bg-white px-2 py-1 dark:border-white/15 dark:bg-white/5"
        />
      </label>
      {draftDate !== savedDate ? (
        <button
          type="submit"
          disabled={saving}
          className={secondaryButtonClass}
        >
          {copy.save}
        </button>
      ) : null}
      {analysisIsOutdated ? <span>{copy.outdatedAnalysis}</span> : null}
      {saveFailed ? (
        <span role="alert" className="text-rouge dark:text-rose-300">
          {copy.saveError}
        </span>
      ) : null}
    </form>
  );
}
