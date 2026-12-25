import unittest
from types import SimpleNamespace

from transcriber.audio import AudioSpan, silence
from transcriber.speaker_separator import SpeakerSeparator

UTTERANCE = AudioSpan(start_seconds=100, samples=silence(10))


def turn(voice, start, end):
    return SimpleNamespace(speaker=voice, start=start, end=end)


class ScriptedDiarizer:
    def __init__(self, *turns):
        self._turns = turns

    def process(self, samples):
        return self

    def sort_by_start_time(self):
        return self._turns


def spans(*diarized_turns):
    parts = SpeakerSeparator(ScriptedDiarizer(*diarized_turns)).split(UTTERANCE)
    return [(part.start_seconds, part.end_seconds) for part in parts]


class SpeakerSeparatorTest(unittest.TestCase):
    def test_splits_halfway_between_two_voices(self):
        self.assertEqual(spans(turn(0, 1, 4), turn(1, 5, 9)), [(100, 104.5), (104.5, 110)])

    def test_same_voice_resuming_is_not_split(self):
        self.assertEqual(spans(turn(0, 1, 4), turn(0, 5, 9)), [(100, 110)])

    def test_interjection_during_a_turn_does_not_split_it(self):
        self.assertEqual(spans(turn(0, 1, 9), turn(1, 4, 5)), [(100, 110)])

    def test_utterance_without_detected_turn_stays_whole(self):
        self.assertEqual(spans(), [(100, 110)])
