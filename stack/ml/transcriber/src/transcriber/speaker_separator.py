"""Splits an utterance where the speaker changes, so two voices never share a caption.

The model that hears who speaks when is called a diarizer.
"""

from itertools import pairwise

import sherpa_onnx

from transcriber.audio import AudioSpan, sample_count


class SpeakerSeparator:
    def __init__(self, diarizer: sherpa_onnx.OfflineSpeakerDiarization) -> None:
        self._diarizer = diarizer

    def split(self, utterance: AudioSpan) -> list[AudioSpan]:
        """Returns one span per speaker turn. Together they cover the whole utterance."""
        return utterance.split_at(self._voice_changes(utterance))

    def _voice_changes(self, utterance: AudioSpan) -> list[int]:
        """Returns the positions halfway between the turns of two different voices."""
        turns = _without_interjections(self._diarizer.process(utterance.samples).sort_by_start_time())
        return [
            sample_count((turn.end + next_turn.start) / 2)
            for turn, next_turn in pairwise(turns)
            if turn.speaker != next_turn.speaker
        ]


def _without_interjections(turns: list) -> list:
    """Leaves out the turns that start and end during someone else's."""
    main_turns = []
    for turn in turns:
        if not main_turns or turn.end > main_turns[-1].end:
            main_turns.append(turn)
    return main_turns
