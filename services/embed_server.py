"""Text embeddings for the agent's search. Default port 8188.

Stateless: POST /embed turns texts into unit vectors and nothing else. The
catalog owns what is embedded and where the vectors go; this process only
holds the model, loaded once as it starts and kept: about 800 MB. Dropping it
when idle gave nothing back (589 MB loaded, 612 MB after), grew with each load
again, and cost the next question its four seconds (2026-12-26).

    GET  /health  -> {"service": "embed", "model": ..., "dimensions": ..., "loaded": bool}
    POST /embed   {"texts": [...], "kind": "query" | "passage"} -> {"vectors": [[...], ...]}

Models of the E5 family are trained with "query: " and "passage: " in front
of the text; the prefix is added here, per model, so no caller knows about it.
"""
import json
import os
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

MODEL_NAME = os.environ.get("EMBED_MODEL", "intfloat/multilingual-e5-base")
PORT = int(os.environ.get("EMBED_PORT", "8188"))
HOST = os.environ.get("EMBED_HOST", "127.0.0.1")
# The CPU: the GPU is yt-dlp's and ffmpeg's, and a small model answers a query
# on the CPU in a few milliseconds.
DEVICE = os.environ.get("EMBED_DEVICE", "cpu")
# Threads torch may use: the backfill must leave the voice services room.
THREADS = int(os.environ.get("EMBED_THREADS", "4"))
MAX_TEXTS = 256


def prefixed(texts, kind):
    if "e5" not in MODEL_NAME.lower():
        return texts
    tag = "query: " if kind == "query" else "passage: "
    return [tag + t for t in texts]


class Model:
    """The one model, loaded once: by load() as the service starts, or by a
    request that comes first."""

    def __init__(self):
        self._model = None
        self._lock = threading.Lock()
        self.dimensions = 0

    def load(self):
        with self._lock:
            self._load_locked()

    def _load_locked(self):
        if self._model is not None:
            return
        # Imported here: they take seconds, and the port answers meanwhile.
        import torch
        from sentence_transformers import SentenceTransformer

        torch.set_num_threads(THREADS)
        print(f"[embed] loading {MODEL_NAME} on {DEVICE}", flush=True)
        loaded = SentenceTransformer(MODEL_NAME, device=DEVICE)
        self.dimensions = loaded.get_sentence_embedding_dimension()
        self._model = loaded
        print("[embed] ready", flush=True)

    def encode(self, texts, kind):
        with self._lock:
            self._load_locked()
            vectors = self._model.encode(prefixed(texts, kind), normalize_embeddings=True,
                                         convert_to_numpy=True, batch_size=32)
            return [[round(float(x), 6) for x in v] for v in vectors]

    @property
    def loaded(self):
        return self._model is not None


model = Model()


class Handler(BaseHTTPRequestHandler):
    def _send(self, status, payload):
        body = json.dumps(payload).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path != "/health":
            return self._send(404, {"error": "not found"})
        self._send(200, {"service": "embed", "model": MODEL_NAME, "dimensions": model.dimensions, "loaded": model.loaded})

    def do_POST(self):
        if self.path != "/embed":
            return self._send(404, {"error": "not found"})
        try:
            length = int(self.headers.get("Content-Length", "0"))
            body = json.loads(self.rfile.read(length) or b"{}")
            texts = body.get("texts") or []
            kind = body.get("kind") or "passage"
            if not isinstance(texts, list) or not all(isinstance(t, str) for t in texts):
                return self._send(400, {"error": "texts must be a list of strings"})
            if len(texts) > MAX_TEXTS:
                return self._send(400, {"error": f"at most {MAX_TEXTS} texts"})
            if kind not in ("query", "passage"):
                return self._send(400, {"error": "kind is query or passage"})
            vectors = model.encode(texts, kind) if texts else []
            self._send(200, {"vectors": vectors})
        except Exception as e:  # noqa: BLE001 - one bad request must not end the server
            self._send(500, {"error": str(e)})

    def log_message(self, *args):
        pass


if __name__ == "__main__":
    threading.Thread(target=model.load, daemon=True).start()
    print(f"[embed] {MODEL_NAME} on {HOST}:{PORT}", flush=True)
    ThreadingHTTPServer((HOST, PORT), Handler).serve_forever()
