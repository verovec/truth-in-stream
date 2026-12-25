import unittest

import numpy as np

from transcriber.audio import sample_count
from transcriber.utterance_splitter import (
    SILENCE_KEPT_BEFORE_SPEECH_SECONDS,
    UtteranceSplitter,
)

WINDOW_SECONDS = 0.1


class LoudnessDetector:
    """Stands in for the voice model: anything loud is speech, and any silence is a pause."""

    def window_size(self):
        return sample_count(WINDOW_SECONDS)

    def is_speech(self, window):
        return bool(np.abs(window).max() > 0.1)


def sound(seconds, loudness):
    return np.full(sample_count(seconds), loudness, np.float32)


class UtteranceSplitterTest(unittest.TestCase):
    def setUp(self):
        self.splitter = UtteranceSplitter(LoudnessDetector())

    def test_returns_an_utterance_once_the_speaker_pauses(self):
        self.assertEqual(self.splitter.split(sound(2, loudness=0.5)), [])

        [utterance] = self.splitter.split(sound(1, loudness=0))

        self.assertAlmostEqual(utterance.start_seconds, 0)
        self.assertAlmostEqual(utterance.end_seconds, 2 + WINDOW_SECONDS)

    def test_end_of_stream_finishes_the_utterance_in_progress(self):
        self.splitter.split(sound(2, loudness=0.5))

        [utterance] = self.splitter.finish()

        self.assertAlmostEqual(utterance.end_seconds, 2 + WINDOW_SECONDS)
        self.assertIsNone(self.splitter.utterance_in_progress())

    def test_keeps_only_the_silence_just_before_speech(self):
        self.splitter.split(sound(5, loudness=0))
        self.splitter.split(sound(2, loudness=0.5))

        utterance = self.splitter.utterance_in_progress()

        self.assertAlmostEqual(utterance.start_seconds, 5 - SILENCE_KEPT_BEFORE_SPEECH_SECONDS)
        self.assertAlmostEqual(utterance.end_seconds, 7)

    def test_cuts_endless_speech_at_its_quietest_instant_without_losing_audio(self):
        before, breath, after = sound(13, loudness=0.5), sound(0.1, loudness=0.2), sound(1.9, loudness=0.5)

        [utterance] = self.splitter.split(np.concatenate([before, breath, after]))

        self.assertAlmostEqual(utterance.end_seconds, 13.05)
        self.assertAlmostEqual(self.splitter.utterance_in_progress().start_seconds, utterance.end_seconds)
        self.assertAlmostEqual(self.splitter.utterance_in_progress().end_seconds, 15)

    def test_never_cuts_in_a_pause_that_has_just_started(self):
        speech_seconds = 14.6
        speech, start_of_a_pause = sound(speech_seconds, loudness=0.5), sound(0.4, loudness=0.15)

        [utterance] = self.splitter.split(np.concatenate([speech, start_of_a_pause]))

        self.assertLess(utterance.end_seconds, speech_seconds)

    def test_audio_arriving_in_tiny_frames_is_split_the_same_way(self):
        audio = np.concatenate([sound(2, loudness=0.5), sound(1, loudness=0)])

        utterances = [utterance for frame in np.array_split(audio, 1000) for utterance in self.splitter.split(frame)]

        self.assertEqual([round(utterance.end_seconds, 3) for utterance in utterances], [2 + WINDOW_SECONDS])

    def test_silence_is_not_an_utterance(self):
        self.assertEqual(self.splitter.split(sound(20, loudness=0)), [])
        self.assertIsNone(self.splitter.utterance_in_progress())
