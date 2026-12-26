"""Tests for the embedding service (services/embed_server.py), run as the stack
runs it, with a stand-in for the model that takes a second to load.

    python3 scripts/test_embed_server.py
"""
import json
import os
import socket
import subprocess
import sys
import tempfile
import time
import unittest
import urllib.request

SERVER = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "services", "embed_server.py")
FAKE = '''
import time
class SentenceTransformer:
    def __init__(self, name, device): print("LOADED", flush=True); time.sleep(1)
    def get_sentence_embedding_dimension(self): return 2
    def encode(self, texts, **kw): return [[1.0, 0.0] for _ in texts]
'''


class EmbedServerTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        for name, source in (("sentence_transformers", FAKE), ("torch", "def set_num_threads(n): pass\n")):
            with open(os.path.join(self.dir.name, name + ".py"), "w") as f:
                f.write(source)
        with socket.socket() as s:
            s.bind(("127.0.0.1", 0))
            port = s.getsockname()[1]
        self.url = f"http://127.0.0.1:{port}"
        self.server = subprocess.Popen([sys.executable, SERVER], stdout=subprocess.PIPE, text=True,
                                       env={**os.environ, "PYTHONPATH": self.dir.name, "EMBED_PORT": str(port)})

    def tearDown(self):
        self.server.kill()
        self.out = self.server.communicate()[0]
        self.dir.cleanup()

    def health(self):
        for _ in range(100):
            try:
                with urllib.request.urlopen(self.url + "/health", timeout=0.5) as r:
                    return json.load(r)
            except ConnectionError:
                pass
            except urllib.error.URLError as e:
                if not isinstance(e.reason, ConnectionError):
                    raise
            time.sleep(0.05)
        self.fail("the service never answered")

    def test_the_model_is_loaded_before_anybody_asks(self):
        self.assertFalse(self.health()["loaded"], "health answers while the model loads")
        for _ in range(60):
            if self.health()["loaded"]:
                break
            time.sleep(0.05)
        self.assertEqual((self.health()["loaded"], self.health()["dimensions"]), (True, 2))

    def test_a_question_while_it_loads_waits_for_that_one_load(self):
        self.health()
        body = json.dumps({"texts": ["nhạc"], "kind": "query"}).encode()
        with urllib.request.urlopen(urllib.request.Request(self.url + "/embed", body), timeout=5) as r:
            self.assertEqual(json.load(r)["vectors"], [[1.0, 0.0]])
        self.server.kill()
        self.assertEqual(self.server.stdout.read().count("LOADED"), 1)


if __name__ == "__main__":
    unittest.main()
