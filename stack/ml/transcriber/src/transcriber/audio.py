"""The one audio format this service handles: 16 kHz, mono, 16-bit PCM."""

from dataclasses import dataclass

import numpy as np

SAMPLE_RATE = 16_000
BYTES_PER_SAMPLE = 2


@dataclass(frozen=True)
class AudioSpan:
    """A stretch of audio, and where it starts in the stream."""

    start_seconds: float
    samples: np.ndarray

    @property
    def duration_seconds(self) -> float:
        return len(self.samples) / SAMPLE_RATE

    @property
    def end_seconds(self) -> float:
        return self.start_seconds + self.duration_seconds

    def closest_instant(self, seconds: float) -> float:
        """Returns the given time, moved to the start or the end if it is outside this stretch."""
        return min(max(seconds, self.start_seconds), self.end_seconds)

    def followed_by(self, samples: np.ndarray) -> "AudioSpan":
        return AudioSpan(self.start_seconds, np.concatenate([self.samples, samples]))

    def split_at(self, sample_positions: list[int]) -> list["AudioSpan"]:
        """Returns the parts between the given sample positions, losing no audio."""
        starts = [0, *sample_positions]
        parts = np.split(self.samples, sample_positions)
        return [
            AudioSpan(self.start_seconds + start / SAMPLE_RATE, part) for start, part in zip(starts, parts, strict=True)
        ]


def sample_count(seconds: float) -> int:
    return int(seconds * SAMPLE_RATE)


def samples_from_pcm(pcm: bytes) -> np.ndarray:
    return np.frombuffer(pcm, dtype="<i2").astype(np.float32) / 32768


def silence(seconds: float) -> np.ndarray:
    return np.zeros(sample_count(seconds), np.float32)
