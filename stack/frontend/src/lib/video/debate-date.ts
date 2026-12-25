// The "debate day" mode: a video's claims are judged only against what was
// public before the day of the debate. A debate date is a plain YYYY-MM-DD day,
// null when the mode is off.
import type { AppDictionary } from "@/components/i18n/app-i18n";
import { API_BASE, toApiError } from "@/lib/http";
import type { Locale } from "@/lib/i18n/config";
import { formatTemplate } from "@/lib/i18n/text";

// describeDebateDate is the sentence that tells a reader which knowledge the
// verdicts rest on.
export function describeDebateDate(
  debateDate: string,
  t: AppDictionary,
  locale: Locale,
): string {
  const day = new Intl.DateTimeFormat(locale, {
    dateStyle: "long",
    timeZone: "UTC",
  }).format(new Date(debateDate));
  return formatTemplate(t.debateDate.note, { day });
}

// saveDebateDate sets the day of a video's debate, or clears it with "". It
// applies to the next analysis; a stored one is left as it is.
export async function saveDebateDate(
  videoId: string,
  debateDate: string,
): Promise<void> {
  const response = await fetch(
    `${API_BASE}/api/videos/${encodeURIComponent(videoId)}/debate-date`,
    {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ debate_date: debateDate }),
    },
  );
  if (!response.ok) {
    throw await toApiError(response);
  }
}
