# Local embedding server

Turns texts into vectors on this machine, on the CPU, without any account. It
replaces the Voyage AI API for live queries, ingestion and `make refresh-embeddings`.

## Use it

From the repository root:

    make up-local-embeddings

The first run downloads about 700 MB into the Docker image. To do it in every
command, ingestion included, copy the `COMPOSE_FILE` line of `.env.example`
into `.env`. All the settings are in `docker-compose.local-embeddings.yml`.

The server embeds one passage at a time, so more workers do not make it faster.

`make seed` loads placeholder vectors that match no real sentence. For real ones,
without a key, with `COMPOSE_FILE` in `.env`:

    make refresh-embeddings && make seed

This rewrites a committed file, `stack/backend/seed/embeddings.cache.jsonl`.

## How it works

[llama.cpp](https://github.com/ggml-org/llama.cpp) serves
[voyage-4-nano](https://huggingface.co/voyageai/voyage-4-nano), the open-weight
model of the Voyage 4 family. `models.ini` runs it twice: once for live queries,
once at low priority for documents. With a single one, a live query waited 14 s
behind a running ingestion.

The backend side is `stack/backend/internal/embed/local.go`.

## Why this model

Voyage states that the models of the family share one vector space. A corpus
embedded with `voyage-4-large` therefore stays valid, in both directions: no new
ingestion, no migration. This holds for Voyage 4 models only.

Measured on 4 cloud CPU cores:

| | |
|---|---|
| One live query | 0.05 to 0.1 s, 0.25 s during an ingestion |
| Four live queries at once, during an ingestion | 1 s |
| One passage of 1200 characters | 0.7 s, 4000 to 5000 passages an hour |
| Memory | 0.6 to 1.2 GB |
| Right passage ranked first, among the 83 of the evaluation's golden set | 81 % |
| Right passage in the first three | 94 % |

The default thresholds were kept, because the scores spread like those of
`voyage-4-large` (see `defaultVerifyRetrievalThreshold`). On the same golden set, which has
53 claims to match with its 83 passages:

| Threshold | Right passage kept | Other passages kept |
|---|---|---|
| 0.45, evidence given to the verifier | 49 of 53 | 1.5 % |
| 0.6, evidence shown as a direct match | 36 of 53 | 0.3 % |

## Limits

- No local reranker. `multilingual-reranker-small` took 3 to 6 s for 20 passages,
  against a budget of 0.8 s, and ranked no better than the vectors alone. Results
  keep their hybrid search order, unless `MATCH_RERANK=true` and a Voyage key are set.
- Compatibility with `voyage-4-large` vectors is what Voyage announces. It was not
  measured here, for lack of a key.
- `voyage-4-nano` is the smallest of its family: expect `voyage-4-large` to find
  more on difficult queries.

## License

voyage-4-nano: Apache 2.0. llama.cpp: MIT.
