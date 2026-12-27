"""One GET, asked on stdin and answered on stdout, both JSON.

The gateway asks a household service itself, and starts this only when macOS
refuses it the local network ("no route to host", for a program launchd
started): a Python it starts is allowed (agent_service_fetch.go). Nothing but
the standard library, so any Python 3 runs it. Redirects are the gateway's to
follow: it decides where the key may go.

    {"url": ..., "headers": {...}, "limit": bytes}
    {"status": 200, "headers": {...}, "body": base64}  or  {"error": ...}
"""
import base64
import json
import sys
import urllib.error
import urllib.request

TIMEOUT = 5


class Stay(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def get(ask: dict) -> dict:
    # No proxy from the environment: this is for the house's own network.
    opener = urllib.request.build_opener(Stay, urllib.request.ProxyHandler({}))
    request = urllib.request.Request(ask["url"], headers=ask["headers"])
    try:
        try:
            answer = opener.open(request, timeout=TIMEOUT)
        except urllib.error.HTTPError as refused:
            answer = refused
        with answer:
            body = answer.read(ask["limit"])
            headers = {k: v for k, v in answer.headers.items() if k.lower() in ("content-type", "location")}
            return {"status": answer.status, "headers": headers, "body": base64.b64encode(body).decode()}
    except urllib.error.URLError as e:
        return {"error": str(e.reason)}
    except OSError as e:
        return {"error": str(e) or type(e).__name__}


if __name__ == "__main__":
    json.dump(get(json.load(sys.stdin)), sys.stdout)
