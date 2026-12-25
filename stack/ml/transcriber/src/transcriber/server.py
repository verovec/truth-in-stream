"""WebSocket server: one connection is one transcription session.

The README describes the messages exchanged.
"""

import asyncio
import json
import logging
import os
from concurrent.futures import ThreadPoolExecutor
from contextlib import AbstractAsyncContextManager
from dataclasses import asdict
from http import HTTPStatus
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

from websockets.asyncio.server import Request, Response, Server, ServerConnection, serve
from websockets.exceptions import ConnectionClosed

from transcriber.audio_inbox import AudioInbox
from transcriber.models import Models
from transcriber.session import Caption

PORT = 8090
HEALTH_PATH = "/healthz"

logger = logging.getLogger("transcriber")


class TranscriptionServer:
    def __init__(self, models: Models) -> None:
        self._models = models
        # A single thread: the models already use several cores, so sessions take turns.
        self._transcription_thread = ThreadPoolExecutor(max_workers=1)

    async def transcribe(self, connection: ServerConnection) -> None:
        """Runs one session, from the client's first audio frame to the last caption."""
        inbox = AudioInbox()
        try:
            # If the connection breaks, receiving fails, and the group then stops transcribing.
            async with asyncio.TaskGroup() as tasks:
                tasks.create_task(inbox.fill_from(connection))
                tasks.create_task(self._send_captions(inbox, connection))
        except* ConnectionClosed:
            logger.info("client left before the end of its session")

    async def _send_captions(self, inbox: AudioInbox, connection: ServerConnection) -> None:
        session = self._models.open_session(_max_speakers(connection.request))
        event_loop = asyncio.get_running_loop()
        async for audio in inbox.blocks():
            captions = await event_loop.run_in_executor(self._transcription_thread, session.hear, audio)
            await _send(captions, connection)
        last_captions = await event_loop.run_in_executor(self._transcription_thread, session.finish)
        await _send(last_captions, connection)


async def _send(captions: list[Caption], connection: ServerConnection) -> None:
    for caption in captions:
        await connection.send(json.dumps(asdict(caption), ensure_ascii=False))


def _max_speakers(request: Request) -> int | None:
    query = parse_qs(urlsplit(request.path).query)
    return int(query["max_speakers"][0]) if "max_speakers" in query else None


def _answer_health_check(connection: ServerConnection, request: Request) -> Response | None:
    if request.path == HEALTH_PATH:
        return connection.respond(HTTPStatus.OK, "ok\n")
    return None


def listen(models: Models, host: str, port: int) -> AbstractAsyncContextManager[Server]:
    # origins=[None] refuses browsers: only backends, which send no Origin header, may connect.
    return serve(
        TranscriptionServer(models).transcribe,
        host,
        port,
        origins=[None],
        process_request=_answer_health_check,
    )


async def run(models: Models) -> None:
    async with listen(models, "0.0.0.0", PORT) as server:
        logger.info("ready on port %d", PORT)
        await server.serve_forever()


def main() -> None:
    logging.basicConfig(level=logging.INFO)
    logging.getLogger("websockets").setLevel(logging.WARNING)
    models_directory = Path(os.environ.get("TRANSCRIBER_MODELS_DIRECTORY", "models"))
    # Docker Compose passes an empty value when the variable is not set.
    threads = int(os.environ.get("TRANSCRIBER_THREADS") or 4)
    asyncio.run(run(Models(models_directory, threads)))
