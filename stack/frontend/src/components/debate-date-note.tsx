"use client";

import { useAppI18n } from "@/components/i18n/app-i18n";
import { describeDebateDate } from "@/lib/video/debate-date";

// DebateDateNote tells the reader that the verdicts only use what was known
// before the debate. It renders nothing when the mode is off.
export function DebateDateNote({ debateDate }: { debateDate: string | null }) {
  const { t, locale } = useAppI18n();
  if (debateDate === null) {
    return null;
  }
  return (
    <p className="text-xs text-ink/60 dark:text-paper/60">
      {describeDebateDate(debateDate, t, locale)}
    </p>
  );
}
