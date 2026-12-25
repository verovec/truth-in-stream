"""Finds where to cut the speech of someone who does not pause.

After 15 s without a pause, speech is cut at its quietest instant between 12 and
14 s. A later cut could leave a near silence, for which the recognizer invents
words.
"""

import numpy as np

from transcriber.audio import AudioSpan, sample_count

LONGEST_SPEECH_SECONDS = 15
EARLIEST_CUT_SECONDS = 12
LATEST_CUT_SECONDS = 14
QUIET_INSTANT_SECONDS = 0.1


def is_too_long(speech: AudioSpan) -> bool:
    return speech.duration_seconds >= LONGEST_SPEECH_SECONDS


def quietest_cut_position(speech: AudioSpan) -> int:
    """Returns the middle of the quietest instant at which a cut is allowed."""
    instant_length = sample_count(QUIET_INSTANT_SECONDS)
    instant_starts = range(sample_count(EARLIEST_CUT_SECONDS), sample_count(LATEST_CUT_SECONDS), instant_length)
    loudness = [np.square(speech.samples[start : start + instant_length]).mean() for start in instant_starts]
    return instant_starts[np.argmin(loudness)] + instant_length // 2
