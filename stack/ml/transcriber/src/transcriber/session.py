"""One transcription session: audio goes in, captions come out."""

from dataclasses import dataclass

from transcriber.audio import AudioSpan, samples_from_pcm
from transcriber.known_voices import UNKNOWN_SPEAKER, KnownVoices
from transcriber.speaker_separator import SpeakerSeparator
from transcriber.speech_recognizer import SpeechRecognizer, Transcript
from transcriber.utterance_splitter import UtteranceSplitter


@dataclass(frozen=True)
class Caption:
    """What one speaker said. A caption that is not final is a draft, replaced by the next one."""

    text: str
    speaker: str
    start_ms: int
    end_ms: int
    final: bool


class TranscriptionSession:
    def __init__(
        self,
        utterance_splitter: UtteranceSplitter,
        speaker_separator: SpeakerSeparator,
        speech_recognizer: SpeechRecognizer,
        known_voices: KnownVoices,
    ) -> None:
        self._utterance_splitter = utterance_splitter
        self._speaker_separator = speaker_separator
        self._speech_recognizer = speech_recognizer
        self._known_voices = known_voices

    def hear(self, pcm: bytes) -> list[Caption]:
        """Returns the captions of finished utterances, then a draft of the one in progress."""
        captions = self._final_captions(self._utterance_splitter.split(samples_from_pcm(pcm)))
        draft = self._draft()
        return [*captions, draft] if draft else captions

    def finish(self) -> list[Caption]:
        """Returns the captions of the utterance that the end of the stream cut short."""
        return self._final_captions(self._utterance_splitter.finish())

    def _final_captions(self, utterances: list[AudioSpan]) -> list[Caption]:
        captions = []
        for utterance in utterances:
            for speaker_turn in self._speaker_separator.split(utterance):
                transcript = self._speech_recognizer.transcribe(speaker_turn)
                if transcript:
                    speaker = self._known_voices.identify(speaker_turn, transcript.duration_seconds)
                    captions.append(_caption(transcript, speaker, final=True))
        return captions

    def _draft(self) -> Caption | None:
        utterance = self._utterance_splitter.utterance_in_progress()
        if not utterance:
            return None
        transcript = self._speech_recognizer.transcribe(utterance)
        if not transcript:
            return None
        return _caption(transcript, UNKNOWN_SPEAKER, final=False)


def _caption(transcript: Transcript, speaker: str, *, final: bool) -> Caption:
    return Caption(
        text=transcript.text,
        speaker=speaker,
        start_ms=round(transcript.start_seconds * 1000),
        end_ms=round(transcript.end_seconds * 1000),
        final=final,
    )
