import unittest
from types import SimpleNamespace

from transcriber.audio import AudioSpan, silence
from transcriber.speech_recognizer import SpeechRecognizer, Transcript

NOTHING_RECOGNIZED = SimpleNamespace(text="", timestamps=[], durations=[])
TWO_WORDS_RECOGNIZED = SimpleNamespace(text=" Le chômage", timestamps=[0.2, 0.5, 0.9], durations=[0.3, 0.4, 0.1])


class ScriptedSpeechModel:
    """Gives the scripted results in turn, whatever the audio."""

    def __init__(self, *results):
        self._results = list(results)

    def create_stream(self):
        return SimpleNamespace(accept_waveform=lambda sample_rate, samples: None)

    def decode_stream(self, stream):
        stream.result = self._results.pop(0)


def transcribe(*results):
    speech = AudioSpan(start_seconds=10, samples=silence(2))
    return SpeechRecognizer(ScriptedSpeechModel(*results)).transcribe(speech)


class SpeechRecognizerTest(unittest.TestCase):
    def test_transcript_is_timed_in_the_stream(self):
        self.assertEqual(transcribe(TWO_WORDS_RECOGNIZED), Transcript("Le chômage", 10.2, 11.0))

    def test_second_attempt_is_timed_without_the_added_silence(self):
        self.assertEqual(transcribe(NOTHING_RECOGNIZED, TWO_WORDS_RECOGNIZED), Transcript("Le chômage", 10.0, 10.5))

    def test_words_never_end_after_the_audio(self):
        late_word = SimpleNamespace(text=" Oui", timestamps=[1.8], durations=[0.5])

        self.assertEqual(transcribe(late_word), Transcript("Oui", 11.8, 12.0))

    def test_silence_gives_no_transcript(self):
        self.assertIsNone(transcribe(NOTHING_RECOGNIZED, NOTHING_RECOGNIZED))
