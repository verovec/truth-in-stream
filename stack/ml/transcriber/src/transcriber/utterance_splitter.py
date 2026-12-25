"""Cuts a continuous audio stream into utterances, at the pauses between sentences.

All the audio around speech is kept: dropping what the voice detector calls
silence loses the first and last words of quiet speakers.
"""

import numpy as np
import sherpa_onnx

from transcriber.audio import AudioSpan, sample_count, silence
from transcriber.endless_speech import is_too_long, quietest_cut_position

# Leaves the voice detector time to notice a last word, then the pause after it.
SILENCE_ENDING_THE_STREAM_SECONDS = 2
SILENCE_KEPT_BEFORE_SPEECH_SECONDS = 1
NO_SAMPLES = silence(0)


class UtteranceSplitter:
    def __init__(self, voice_detector: sherpa_onnx.VadModel) -> None:
        self._voice_detector = voice_detector
        self._window_size = voice_detector.window_size()
        self._incomplete_window = NO_SAMPLES
        self._audio_since_last_cut = AudioSpan(0, NO_SAMPLES)
        self._is_speaking = False

    def split(self, samples: np.ndarray) -> list[AudioSpan]:
        """Listens to the next samples and returns the utterances they complete."""
        samples = np.concatenate([self._incomplete_window, samples])
        complete_length = len(samples) - len(samples) % self._window_size
        self._incomplete_window = samples[complete_length:]
        utterances = []
        for start in range(0, complete_length, self._window_size):
            finished_utterance = self._listen_to_window(samples[start : start + self._window_size])
            if finished_utterance:
                utterances.append(finished_utterance)
        return utterances

    def finish(self) -> list[AudioSpan]:
        """Returns the utterance that the end of the stream cut short, if any."""
        return self.split(silence(SILENCE_ENDING_THE_STREAM_SECONDS))

    def utterance_in_progress(self) -> AudioSpan | None:
        return self._audio_since_last_cut if self._is_speaking else None

    def _listen_to_window(self, window: np.ndarray) -> AudioSpan | None:
        """Returns the utterance that ends with this window, if one does."""
        self._audio_since_last_cut = self._audio_since_last_cut.followed_by(window)
        was_speaking = self._is_speaking
        self._is_speaking = self._voice_detector.is_speech(window)
        just_paused = was_speaking and not self._is_speaking

        if just_paused:
            return self._cut_at(len(self._audio_since_last_cut.samples))
        if self._is_speaking and is_too_long(self._audio_since_last_cut):
            return self._cut_at(quietest_cut_position(self._audio_since_last_cut))
        if not self._is_speaking:
            self._forget_old_silence()
        return None

    def _cut_at(self, position: int) -> AudioSpan:
        """Returns the audio before the cut, and keeps the rest for the next utterance."""
        utterance, self._audio_since_last_cut = self._audio_since_last_cut.split_at([position])
        return utterance

    def _forget_old_silence(self) -> None:
        kept_length = sample_count(SILENCE_KEPT_BEFORE_SPEECH_SECONDS)
        old_length = max(0, len(self._audio_since_last_cut.samples) - kept_length)
        _old_silence, self._audio_since_last_cut = self._audio_since_last_cut.split_at([old_length])
