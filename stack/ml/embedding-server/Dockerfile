# syntax=docker/dockerfile:1

FROM ghcr.io/ggml-org/llama.cpp:server-b13681@sha256:51eedc876589a6ac3f0d99b62aa37a538250801c3045e9fdf344cd3c3bdd63fe
WORKDIR /app

# Pinned by checksum: a changed upstream file fails the build.
ADD --chmod=644 --checksum=sha256:c6ed6cc898d50ae1a4492809affadc6c0d023f8ac05c07a37abe20c563152560 \
    https://huggingface.co/MongoDB/voyage-4-nano-GGUF/resolve/03547551689253732502486d62de4cd0970d6564/voyage-4-nano-Q8_0.gguf \
    voyage-4-nano.gguf
COPY --chmod=644 models.ini .

USER nobody
# Verbosity 2 keeps warnings and errors, not three lines per embedded text.
CMD ["--models-preset", "models.ini", "--log-verbosity", "2"]
