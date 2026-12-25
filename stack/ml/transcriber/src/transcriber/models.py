"""Loads the speech models once, and opens sessions that share them."""

from pathlib import Path

import sherpa_onnx

from transcriber.audio import SAMPLE_RATE
from transcriber.known_voices import KnownVoices
from transcriber.session import TranscriptionSession
from transcriber.speaker_separator import SpeakerSeparator
from transcriber.speech_recognizer import SpeechRecognizer
from transcriber.utterance_splitter import UtteranceSplitter

# Lower than the detector's usual 0.5, which misses quiet speakers altogether.
SPEECH_PROBABILITY_THRESHOLD = 0.3
PAUSE_ENDING_AN_UTTERANCE_SECONDS = 0.5


class Models:
    def __init__(self, directory: Path, threads: int) -> None:
        # Shared by the diarizer and KnownVoices, which both compare voices.
        voiceprint_config = sherpa_onnx.SpeakerEmbeddingExtractorConfig(
            str(directory / "voiceprint.onnx"), num_threads=threads
        )
        self._voice_detector_file = directory / "silero_vad.onnx"
        self._speech_recognizer = SpeechRecognizer(_load_speech_model(directory / "parakeet", threads))
        self._speaker_separator = SpeakerSeparator(
            _load_diarizer(directory / "diarizer.onnx", voiceprint_config, threads)
        )
        self._voiceprint_extractor = sherpa_onnx.SpeakerEmbeddingExtractor(voiceprint_config)

    def open_session(self, max_speakers: int | None) -> TranscriptionSession:
        return TranscriptionSession(
            # The voice detector remembers what it heard, so sessions cannot share it.
            UtteranceSplitter(_load_voice_detector(self._voice_detector_file)),
            self._speaker_separator,
            self._speech_recognizer,
            KnownVoices(self._voiceprint_extractor, max_speakers),
        )


def _load_voice_detector(model_file: Path) -> sherpa_onnx.VadModel:
    silero = sherpa_onnx.SileroVadModelConfig(
        str(model_file),
        threshold=SPEECH_PROBABILITY_THRESHOLD,
        min_silence_duration=PAUSE_ENDING_AN_UTTERANCE_SECONDS,
    )
    return sherpa_onnx.VadModel.create(sherpa_onnx.VadModelConfig(silero_vad=silero, sample_rate=SAMPLE_RATE))


def _load_speech_model(directory: Path, threads: int) -> sherpa_onnx.OfflineRecognizer:
    return sherpa_onnx.OfflineRecognizer.from_transducer(
        encoder=str(directory / "encoder.int8.onnx"),
        decoder=str(directory / "decoder.int8.onnx"),
        joiner=str(directory / "joiner.int8.onnx"),
        tokens=str(directory / "tokens.txt"),
        model_type="nemo_transducer",
        num_threads=threads,
    )


def _load_diarizer(
    model_file: Path, voiceprint_config: sherpa_onnx.SpeakerEmbeddingExtractorConfig, threads: int
) -> sherpa_onnx.OfflineSpeakerDiarization:
    segmentation = sherpa_onnx.OfflineSpeakerSegmentationModelConfig(
        pyannote=sherpa_onnx.OfflineSpeakerSegmentationPyannoteModelConfig(str(model_file)),
        num_threads=threads,
    )
    return sherpa_onnx.OfflineSpeakerDiarization(
        sherpa_onnx.OfflineSpeakerDiarizationConfig(
            segmentation, voiceprint_config, clustering=sherpa_onnx.FastClusteringConfig()
        )
    )
