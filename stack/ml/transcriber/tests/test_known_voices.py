import unittest

import numpy as np

from transcriber.audio import AudioSpan
from transcriber.known_voices import UNKNOWN_SPEAKER, KnownVoices

FIRST_VOICE = [1.0, 0.0]
FIRST_VOICE_ANOTHER_DAY = [0.8, 0.2]
SECOND_VOICE = [0.0, 1.0]


class FakeStream:
    def accept_waveform(self, sample_rate, samples):
        self.samples = samples

    def input_finished(self):
        pass


class AudioIsVoiceprint:
    """Stands in for the voiceprint model: the audio itself serves as the voiceprint."""

    def create_stream(self):
        return FakeStream()

    def compute(self, stream):
        return stream.samples


class KnownVoicesTest(unittest.TestCase):
    def setUp(self):
        self.voices = KnownVoices(AudioIsVoiceprint(), max_speakers=None)

    def hear(self, voice, spoken_seconds=5.0):
        return self.voices.identify(AudioSpan(0, np.array(voice)), spoken_seconds)

    def test_same_voice_keeps_its_label_and_new_voice_gets_the_next(self):
        self.assertEqual(self.hear(FIRST_VOICE), "A")
        self.assertEqual(self.hear(SECOND_VOICE), "B")
        self.assertEqual(self.hear(FIRST_VOICE_ANOTHER_DAY), "A")

    def test_new_voice_too_short_to_judge_stays_unknown(self):
        self.assertEqual(self.hear(FIRST_VOICE, spoken_seconds=0.4), UNKNOWN_SPEAKER)
        self.assertEqual(self.hear(SECOND_VOICE), "A")

    def test_known_voice_is_recognized_even_when_short(self):
        self.hear(FIRST_VOICE)

        self.assertEqual(self.hear(FIRST_VOICE_ANOTHER_DAY, spoken_seconds=0.4), "A")

    def test_labels_never_run_out(self):
        voices_nothing_alike = np.eye(28)

        labels = [self.hear(voice) for voice in voices_nothing_alike]

        self.assertEqual(labels[:2], ["A", "B"])
        self.assertEqual(labels[-3:], ["Z", "AA", "BB"])

    def test_beyond_max_speakers_the_closest_known_voice_wins(self):
        self.voices = KnownVoices(AudioIsVoiceprint(), max_speakers=1)
        self.hear(FIRST_VOICE)

        self.assertEqual(self.hear(SECOND_VOICE), "A")
        self.assertEqual(self.hear(SECOND_VOICE, spoken_seconds=0.4), "A")
