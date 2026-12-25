import unittest

from transcriber.audio import AudioSpan, silence
from transcriber.session import Caption, TranscriptionSession
from transcriber.speech_recognizer import Transcript

ANY_AUDIO = b"\x00\x00"
UTTERANCE = AudioSpan(start_seconds=0, samples=silence(2))
TRANSCRIPT = Transcript("Merci bien.", 1.0, 1.8)
ONE_CAPTION_PER_SPEAKER = [
    Caption("Merci bien.", "A", 1000, 1800, final=True),
    Caption("Merci bien.", "B", 1000, 1800, final=True),
]


class FakeSplitter:
    def __init__(self, finished=(), in_progress=None, cut_short=()):
        self._finished = finished
        self._in_progress = in_progress
        self._cut_short = cut_short

    def split(self, samples):
        return self._finished

    def finish(self):
        return self._cut_short

    def utterance_in_progress(self):
        return self._in_progress


class FakeRecognizer:
    def __init__(self, transcript):
        self.transcript = transcript

    def transcribe(self, speech):
        return self.transcript


class HalfwaySeparator:
    def split(self, utterance):
        return utterance.split_at([len(utterance.samples) // 2])


class AlternatingVoices:
    def __init__(self):
        self._labels = iter("ABAB")
        self.spoken_seconds = []

    def identify(self, speech, spoken_seconds):
        self.spoken_seconds.append(spoken_seconds)
        return next(self._labels)


def session(splitter, transcript=TRANSCRIPT, voices=None):
    return TranscriptionSession(splitter, HalfwaySeparator(), FakeRecognizer(transcript), voices or AlternatingVoices())


class TranscriptionSessionTest(unittest.TestCase):
    def test_finished_utterance_gives_one_final_caption_per_speaker(self):
        captions = session(FakeSplitter(finished=[UTTERANCE])).hear(ANY_AUDIO)

        self.assertEqual(captions, ONE_CAPTION_PER_SPEAKER)

    def test_voice_is_judged_without_the_silence_around_the_words(self):
        voices = AlternatingVoices()
        session(FakeSplitter(finished=[UTTERANCE]), voices=voices).hear(ANY_AUDIO)

        self.assertEqual([round(seconds, 3) for seconds in voices.spoken_seconds], [0.8, 0.8])

    def test_utterance_in_progress_gives_a_draft_without_speaker(self):
        captions = session(FakeSplitter(in_progress=UTTERANCE)).hear(ANY_AUDIO)

        self.assertEqual(captions, [Caption("Merci bien.", "", 1000, 1800, final=False)])

    def test_utterance_cut_short_by_the_end_gives_final_captions(self):
        captions = session(FakeSplitter(cut_short=[UTTERANCE])).finish()

        self.assertEqual(captions, ONE_CAPTION_PER_SPEAKER)

    def test_noise_without_words_gives_no_caption(self):
        noisy_splitter = FakeSplitter(finished=[UTTERANCE], in_progress=UTTERANCE, cut_short=[UTTERANCE])
        noisy_session = session(noisy_splitter, transcript=None)

        self.assertEqual(noisy_session.hear(ANY_AUDIO), [])
        self.assertEqual(noisy_session.finish(), [])
