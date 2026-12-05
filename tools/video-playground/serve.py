"""Serve the standalone video playground. Run: python serve.py [--port 8793] [--open]."""

import argparse
import http.client
import ipaddress
import json
import re
import socket
import threading
import webbrowser
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlencode, urlsplit

ASSET_DIR = Path(__file__).resolve().parent
ASSETS = {
    "/": ("index.html", "text/html"),
    "/index.html": ("index.html", "text/html"),
    "/style.css": ("style.css", "text/css"),
    "/app.js": ("app.js", "text/javascript"),
}
MAX_REQUEST = 16 * 1024 * 1024
MAX_RESPONSE = 8 * 1024 * 1024
CHUNK = 64 * 1024
TASK_ROUTE = re.compile(r"/api/videos/([A-Za-z0-9][A-Za-z0-9._~-]{0,254})(/content)?")
DNS_LABEL = re.compile(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", re.I)


class RequestError(Exception):
    def __init__(self, status, message):
        super().__init__(message)
        self.status = status


def upstream_origin(value):
    if not value or len(value) > 2048 or any(ord(c) <= 32 or ord(c) >= 127 for c in value):
        raise RequestError(400, "Supply an API origin or its /v1 base URL.")
    try:
        parts = urlsplit(value)
        host = parts.hostname
        port = parts.port
    except ValueError:
        raise RequestError(400, "Invalid API origin.") from None
    if (parts.scheme not in ("http", "https") or not host or port == 0
            or parts.username is not None or parts.password is not None
            or "?" in value or "#" in value or "%" in parts.netloc
            or parts.path not in ("", "/", "/v1", "/v1/")):
        raise RequestError(400, "Supply an API origin or its /v1 base URL.")
    try:
        address = ipaddress.ip_address(host)
    except ValueError:
        if len(host) > 253 or not all(DNS_LABEL.fullmatch(label) for label in host.split(".")):
            raise RequestError(400, "Invalid host in API origin.") from None
        address = None
    if parts.scheme == "http":
        if host == "localhost":
            host = "127.0.0.1"
        elif address is None or not address.is_loopback:
            raise RequestError(400, "HTTP is allowed only for a loopback API. Use HTTPS for remote APIs.")
    return parts.scheme, host, port


def api_route(method, raw_path):
    if len(raw_path) > 2048 or not raw_path.startswith("/") or raw_path.startswith("//"):
        raise RequestError(404, "Unknown path.")
    path, separator, query = raw_path.partition("?")
    if path == "/api/videos/pricing" and method == "GET":
        try:
            params = parse_qs(query, keep_blank_values=True, strict_parsing=True, max_num_fields=1)
        except ValueError:
            raise RequestError(400, "Use a single model parameter.") from None
        models = params.get("model", [])
        if len(models) != 1 or not models[0].strip() or len(models[0]) > 200:
            raise RequestError(400, "Use a single model parameter.")
        return "/v1/videos/pricing?" + urlencode({"model": models[0]}), False
    if separator:
        raise RequestError(400, "This endpoint does not accept a query string.")
    if path == "/api/videos" and method == "POST":
        return "/v1/videos", False
    match = TASK_ROUTE.fullmatch(path)
    if method == "GET" and match and match[1] != "pricing":
        return "/v1/videos/" + match[1] + (match[2] or ""), bool(match[2])
    raise RequestError(404, "Unknown video endpoint.")


class PlaygroundHandler(BaseHTTPRequestHandler):
    server_version = "VideoPlayground"
    timeout = 90

    def log_message(self, *_args):
        # Upstream errors and client request targets can contain credentials.
        pass

    def send_error(self, code, message=None, explain=None):
        self.json_reply(code, {"error": {"message": "Unsupported HTTP request."}})

    def single_header(self, name):
        values = self.headers.get_all(name) or []
        if len(values) > 1:
            raise RequestError(400, "Duplicate request header.")
        return values[0] if values else ""

    def check_local_request(self):
        port = self.server.server_port
        host = self.single_header("Host").lower()
        allowed = {f"127.0.0.1:{port}", f"localhost:{port}"}
        if port == 80:
            allowed.update(("127.0.0.1", "localhost"))
        if host not in allowed:
            raise RequestError(403, "Open the playground on its local address.")
        origin = self.single_header("Origin")
        if origin and origin.lower() != "http://" + host:
            raise RequestError(403, "Cross-origin requests are not allowed.")

    def start_reply(self, status, mime, size=None, extra=()):
        self.send_response(status)
        self.send_header("Content-Type", mime)
        self.send_header("Cache-Control", "no-store")
        self.send_header("X-Content-Type-Options", "nosniff")
        self.send_header("Referrer-Policy", "no-referrer")
        self.send_header("X-Frame-Options", "DENY")
        if size is not None:
            self.send_header("Content-Length", str(size))
        for name, value in extra:
            self.send_header(name, value)
        self.end_headers()

    def json_reply(self, status, body):
        data = json.dumps(body, ensure_ascii=False).encode("utf-8")
        self.start_reply(status, "application/json; charset=utf-8", len(data))
        self.wfile.write(data)

    def do_GET(self):
        self.dispatch("GET")

    def do_POST(self):
        self.dispatch("POST")

    def dispatch(self, method):
        try:
            self.check_local_request()
            if method == "GET" and self.path == "/health":
                return self.json_reply(200, {"ok": True})
            if method == "GET" and self.path in ASSETS:
                name, mime = ASSETS[self.path]
                try:
                    asset = (ASSET_DIR / name).read_bytes()
                except OSError:
                    raise RequestError(404, f"{name} is not available.") from None
                self.start_reply(200, mime + "; charset=utf-8", len(asset))
                self.wfile.write(asset)
                return
            if self.single_header("Sec-Fetch-Site").lower() == "cross-site":
                raise RequestError(403, "Cross-site requests are not allowed.")
            path, content = api_route(method, self.path)
            self.proxy(method, path, content)
        except RequestError as error:
            self.json_reply(error.status, {"error": {"message": str(error)}})
        except (BrokenPipeError, ConnectionResetError, socket.timeout):
            self.close_connection = True

    def post_body(self):
        if self.single_header("Transfer-Encoding"):
            raise RequestError(400, "A Content-Length header is required.")
        if self.single_header("Content-Type").partition(";")[0].strip().lower() != "application/json":
            raise RequestError(415, "Video creation requires application/json.")
        value = self.single_header("Content-Length")
        if not re.fullmatch(r"[0-9]{1,12}", value):
            raise RequestError(411, "A Content-Length header is required.")
        count = int(value)
        if count > MAX_REQUEST:
            raise RequestError(413, "The video request exceeds 16 MiB.")
        body = self.rfile.read(count)
        if len(body) != count:
            raise RequestError(400, "Incomplete video request.")
        try:
            parsed = json.loads(body)
        except (ValueError, UnicodeError, RecursionError):
            raise RequestError(400, "The video request must be a JSON object.") from None
        if not isinstance(parsed, dict):
            raise RequestError(400, "The video request must be a JSON object.")
        return body

    def proxy(self, method, path, content):
        scheme, host, port = upstream_origin(self.single_header("X-Video-Base"))
        auth = self.single_header("Authorization")
        if not re.fullmatch(r"Bearer [!-~]{1,8192}", auth, re.I):
            raise RequestError(401, "Supply a valid Bearer API key.")
        headers = {"Authorization": auth, "Accept": "video/*, application/octet-stream" if content else "application/json"}
        body = None
        if method == "POST":
            body = self.post_body()
            headers["Content-Type"] = "application/json"
            idem = self.single_header("Idempotency-Key")
            if idem:
                if not re.fullmatch(r"[!-~]{1,255}", idem):
                    raise RequestError(400, "Invalid Idempotency-Key.")
                headers["Idempotency-Key"] = idem
        if content:
            byte_range = self.single_header("Range")
            if byte_range:
                if not re.fullmatch(r"bytes=(?:[0-9]{1,20}-[0-9]{0,20}|-[0-9]{1,20})", byte_range):
                    raise RequestError(416, "Unsupported byte range.")
                headers["Range"] = byte_range
        connection_cls = http.client.HTTPSConnection if scheme == "https" else http.client.HTTPConnection
        connection = connection_cls(host, port, timeout=90)
        # http.client makes exactly one request. Never follow a redirect with the key.
        try:
            connection.request(method, path, body=body, headers=headers)
            response = connection.getresponse()
            if 300 <= response.status < 400:
                raise RequestError(502, "The API redirected this request. Check the configured API base URL.")
            if content and response.status in (200, 206):
                self.stream_video(response)
                return
            data = response.read(MAX_RESPONSE + 1)
            if len(data) > MAX_RESPONSE:
                raise RequestError(502, "API response exceeds 8 MiB.")
            try:
                payload = json.loads(data)
            except (ValueError, UnicodeError, RecursionError):
                raise RequestError(response.status if response.status >= 400 else 502, "API returned a non-JSON response.") from None
            self.json_reply(response.status, payload)
        except (http.client.HTTPException, OSError):
            raise RequestError(502, "Unable to read the selected API. Check the API base URL and connectivity.") from None
        finally:
            connection.close()

    def stream_video(self, response):
        mime = response.getheader("Content-Type", "").partition(";")[0].strip().lower()
        if mime != "application/octet-stream" and not re.fullmatch(r"video/[a-z0-9.+-]+", mime):
            raise RequestError(502, "The API returned no video content.")
        size = response.getheader("Content-Length")
        size = int(size) if size and re.fullmatch(r"[0-9]{1,20}", size) else None
        extra = []
        bounds = response.getheader("Content-Range", "")
        if re.fullmatch(r"bytes [0-9]+-[0-9]+/(?:[0-9]+|\*)", bounds):
            extra.append(("Content-Range", bounds))
        if response.getheader("Accept-Ranges", "").lower() == "bytes":
            extra.append(("Accept-Ranges", "bytes"))
        self.start_reply(response.status, mime, size, extra)
        try:
            while chunk := response.read(CHUNK):
                self.wfile.write(chunk)
        except (OSError, http.client.HTTPException):
            # Response headers have already been sent.
            self.close_connection = True


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=8793, help="loopback port (0 selects a free port)")
    parser.add_argument("--open", action="store_true", help="open the playground in the default browser")
    args = parser.parse_args()
    if not 0 <= args.port <= 65535:
        parser.error("--port must be in the range 0–65535")
    with ThreadingHTTPServer(("127.0.0.1", args.port), PlaygroundHandler) as server:
        url = f"http://127.0.0.1:{server.server_port}/"
        print(url, flush=True)
        if args.open:
            threading.Thread(target=webbrowser.open, args=(url,), daemon=True).start()
        try:
            server.serve_forever()
        except KeyboardInterrupt:
            pass


if __name__ == "__main__":
    main()
