"""End-to-end check on real voices. Runs only where the models are: `make transcriber-check`."""

import os
import unittest
import wave
from pathlib import Path

import numpy as np

from transcriber.audio import BYTES_PER_SAMPLE, SAMPLE_RATE
from transcriber.models import Models

MODELS_DIRECTORY = os.environ.get("TRANSCRIBER_MODELS_DIRECTORY")
ONE_SECOND_OF_PCM = SAMPLE_RATE * BYTES_PER_SAMPLE


@unittest.skipUnless(MODELS_DIRECTORY, "needs the speech models")
class RealModelsTest(unittest.TestCase):
    def test_transcribes_french_and_tells_two_voices_apart(self):
        recordings = Path(MODELS_DIRECTORY) / "parakeet" / "test_wavs"
        pause = bytes(ONE_SECOND_OF_PCM)
        audio = pause.join([_pcm(recordings / "fr.wav"), _pcm(recordings / "es.wav"), _pcm(recordings / "fr.wav")])
        session = Models(Path(MODELS_DIRECTORY), threads=4).open_session(max_speakers=None)

        captions = []
        for start in range(0, len(audio), ONE_SECOND_OF_PCM):
            captions += session.hear(audio[start : start + ONE_SECOND_OF_PCM])
        captions += session.finish()

        final_captions = [caption for caption in captions if caption.final]
        for caption in final_captions:
            print(f"{caption.start_ms / 1000:6.1f}s {caption.speaker}: {caption.text}")
        self.assertEqual([caption.speaker for caption in final_captions], ["A", "B", "A"])
        self.assertIn("ce que votre pays peut faire pour vous", final_captions[0].text)


def _pcm(path: Path) -> bytes:
    """Reads a mono 16-bit recording, resampled to the rate the service expects."""
    with wave.open(str(path)) as recording:
        samples = np.frombuffer(recording.readframes(recording.getnframes()), "<i2")
        original_rate = recording.getframerate()
    resampled_times = np.arange(0, len(samples) / original_rate, 1 / SAMPLE_RATE)
    return np.interp(resampled_times * original_rate, np.arange(len(samples)), samples).astype("<i2").tobytes()
