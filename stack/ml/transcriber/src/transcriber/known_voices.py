"""Keeps the same label for the same voice throughout one session.

Labels are anonymous ("A", "B", ...). Voiceprints live in memory only and are
forgotten when the session ends.
"""

from string import ascii_uppercase

import numpy as np
import sherpa_onnx

from transcriber.audio import SAMPLE_RATE, AudioSpan

# Measured on French recordings: two extracts of one voice score 0.56 to 0.91,
# two different voices stay below 0.40.
SAME_VOICE_SIMILARITY = 0.45
# A shorter reply from someone already heard often looks like a new voice.
SHORTEST_NEW_VOICE_SECONDS = 1.5
UNKNOWN_SPEAKER = ""


class KnownVoices:
    def __init__(self, voiceprint_extractor: sherpa_onnx.SpeakerEmbeddingExtractor, max_speakers: int | None) -> None:
        self._voiceprint_extractor = voiceprint_extractor
        self._max_speakers = max_speakers
        self._known_voiceprints: dict[str, np.ndarray] = {}

    def identify(self, audio: AudioSpan, spoken_seconds: float) -> str:
        """Returns the label of the voice speaking, remembering it if it is new.

        spoken_seconds leaves out the silence around the words.
        """
        voiceprint = self._voiceprint(audio)
        closest_label, similarity = self._closest_voice(voiceprint)
        is_same_voice = similarity >= SAME_VOICE_SIMILARITY
        speaker_limit_is_reached = self._max_speakers is not None and len(self._known_voiceprints) >= self._max_speakers
        if is_same_voice or speaker_limit_is_reached:
            return closest_label
        if spoken_seconds < SHORTEST_NEW_VOICE_SECONDS:
            return UNKNOWN_SPEAKER
        return self._remember(voiceprint)

    def _closest_voice(self, voiceprint: np.ndarray) -> tuple[str, float]:
        """Returns the label of the most similar known voice, and how similar it is."""
        if not self._known_voiceprints:
            return UNKNOWN_SPEAKER, 0
        similarities = {label: _similarity(voiceprint, known) for label, known in self._known_voiceprints.items()}
        closest_label = max(similarities, key=similarities.get)
        return closest_label, similarities[closest_label]

    def _remember(self, voiceprint: np.ndarray) -> str:
        new_label = _label(len(self._known_voiceprints))
        self._known_voiceprints[new_label] = voiceprint
        return new_label

    def _voiceprint(self, audio: AudioSpan) -> np.ndarray:
        stream = self._voiceprint_extractor.create_stream()
        stream.accept_waveform(SAMPLE_RATE, audio.samples)
        stream.input_finished()
        return np.array(self._voiceprint_extractor.compute(stream))


def _label(voice_index: int) -> str:
    """Returns A to Z, then AA, BB, and so on."""
    repetitions, letter_index = divmod(voice_index, len(ascii_uppercase))
    return ascii_uppercase[letter_index] * (repetitions + 1)


def _similarity(first: np.ndarray, second: np.ndarray) -> float:
    return float(first @ second / (np.linalg.norm(first) * np.linalg.norm(second)))
