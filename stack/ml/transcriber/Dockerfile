# syntax=docker/dockerfile:1

# Downloads the speech models once: Docker caches these layers.
# Each file is pinned by checksum, so a changed upstream file fails the build.
FROM python:3.12-slim AS models
ARG RELEASES=https://github.com/k2-fsa/sherpa-onnx/releases/download
WORKDIR /downloads
ADD --checksum=sha256:146a05bee1b4469581783aa27b6d24e0c6fe3da95c7771bb869d84f3328a743d \
    ${RELEASES}/asr-models/sherpa-onnx-nemo-parakeet-tdt-0.6b-ultra-int8.tar.bz2 parakeet.tar.bz2
ADD --checksum=sha256:24615ee884c897d9d2ba09bb4d30da6bb1b15e685065962db5b02e76e4996488 \
    ${RELEASES}/speaker-segmentation-models/sherpa-onnx-pyannote-segmentation-3-0.tar.bz2 diarizer.tar.bz2
ADD --checksum=sha256:9e2449e1087496d8d4caba907f23e0bd3f78d91fa552479bb9c23ac09cbb1fd6 \
    ${RELEASES}/asr-models/silero_vad.onnx /models/silero_vad.onnx
ADD --checksum=sha256:ce2c5db3fb2c438f1d58de35577c951bc27ea0d41ef74968de4a480a1a59e39b \
    ${RELEASES}/speaker-recongition-models/wespeaker_en_voxceleb_resnet34_LM.onnx /models/voiceprint.onnx
RUN python -m tarfile -e parakeet.tar.bz2 \
    && python -m tarfile -e diarizer.tar.bz2 \
    && mv sherpa-onnx-nemo-parakeet-tdt-0.6b-ultra-int8 /models/parakeet \
    && mv sherpa-onnx-pyannote-segmentation-3-0/model.onnx /models/diarizer.onnx \
    && chmod -R a+rX /models

FROM python:3.12-slim
WORKDIR /app
COPY --from=models /models /models
COPY . .
RUN pip install --no-cache-dir .
ENV TRANSCRIBER_MODELS_DIRECTORY=/models
USER nobody
CMD ["transcriber"]
