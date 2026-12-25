"""Keeps receiving audio while earlier audio is being transcribed."""

import asyncio
from collections.abc import AsyncIterator

from websockets.asyncio.server import ServerConnection

from transcriber.audio import BYTES_PER_SAMPLE

END_OF_AUDIO = "end"
SECONDS_BETWEEN_BLOCKS = 0.5


class AudioInbox:
    def __init__(self) -> None:
        self._received = bytearray()
        self._is_complete = False

    async def fill_from(self, connection: ServerConnection) -> None:
        async for message in connection:
            if message == END_OF_AUDIO:
                break
            self._received += message
        self._is_complete = True

    async def blocks(self) -> AsyncIterator[bytes]:
        """Yields everything received since the previous block, until the audio ends.

        Nothing is yielded while no audio arrives, as when the viewer pauses the video.
        A slow machine gets fewer, larger blocks instead of falling ever further behind.
        """
        while self._has_samples() or not self._is_complete:
            await asyncio.sleep(SECONDS_BETWEEN_BLOCKS)
            if self._has_samples():
                yield self._take_samples()

    def _has_samples(self) -> bool:
        return len(self._received) >= BYTES_PER_SAMPLE

    def _take_samples(self) -> bytes:
        """Takes the whole samples received. Half a sample waits for its other half."""
        whole_samples_length = len(self._received) // BYTES_PER_SAMPLE * BYTES_PER_SAMPLE
        block = bytes(self._received[:whole_samples_length])
        del self._received[:whole_samples_length]
        return block
