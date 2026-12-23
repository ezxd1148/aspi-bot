#!/usr/bin/env python3
"""Mock Tally, Telegram and AI HTTP APIs for aspi-bot verification.

Runs two servers:
  * a TLS-intercepting CONNECT proxy the bot reaches via HTTPS_PROXY +
    SSL_CERT_FILE, serving the production API hosts locally;
  * a plain HTTP control API used by aspi-control to enqueue submissions and
    Telegram updates and to read back recorded requests.

This process is verification scaffolding. It never talks to the real network.
"""

import http.server
import json
import socket
import socketserver
import ssl
import sys
import threading
import time
import urllib.parse

LOCK = threading.Lock()
STATE = {
    "submissions": [],          # Tally submissions currently on the form
    "updates": [],              # Telegram updates waiting for getUpdates
    "next_update_id": 1,
    "calls": [],                # recorded API calls [{method, params, url, host}]
    "next_msg_id": 100,
    "ai_reply": "CLEAN",        # reply content for chat completion requests
}


def record_call(method, params, url="", host=""):
    with LOCK:
        STATE["calls"].append(
            {"method": method, "params": params, "url": url, "host": host, "ts": time.time()}
        )


def telegram_result(method, params):
    """Record one Telegram Bot API call and return its fake result."""
    record_call(method, params, host="api.telegram.org")
    if method == "getUpdates":
        with LOCK:
            if STATE["updates"]:
                ups = STATE["updates"]
                STATE["updates"] = []
                return 200, {"ok": True, "result": ups}
        time.sleep(0.4)  # keep the bot's empty long-poll loop quiet
        return 200, {"ok": True, "result": []}
    with LOCK:
        if method == "sendMessage":
            STATE["next_msg_id"] += 1
            return 200, {"ok": True, "result": {"message_id": STATE["next_msg_id"]}}
    return 200, {"ok": True, "result": True}


def ai_result(url, host, body):
    """Answer an OpenAI-compatible chat completion with the configured reply."""
    record_call("chat/completions", body, url=url, host=host)
    with LOCK:
        reply = STATE["ai_reply"]
    return 200, {
        "choices": [{"message": {"content": reply}}],
    }


def handle_api(host, method, path, headers, body):
    """Route one intercepted HTTPS request by host and path."""
    parsed = urllib.parse.urlsplit(path)
    p = parsed.path
    if host == "api.tally.so":
        record_call(method, body.decode("utf-8", "replace") if body else "", url=path, host=host)
        parts = [x for x in p.split("/") if x]
        # /forms/<form>/submissions or /forms/<form>/submissions/<id>
        if len(parts) >= 3 and parts[0] == "forms" and parts[2] == "submissions":
            sid = parts[3] if len(parts) > 3 else None
            with LOCK:
                if method == "GET":
                    subs = list(STATE["submissions"])
                    return 200, {"submissions": subs, "hasMore": False}
                if method == "DELETE" and sid:
                    before = len(STATE["submissions"])
                    STATE["submissions"] = [s for s in STATE["submissions"] if s.get("id") != sid]
                    if len(STATE["submissions"]) < before:
                        return 200, {"ok": True}
                    return 404, {"error": "not found"}
        return 404, {"error": "unknown tally path"}

    if host == "api.telegram.org":
        # /bot<token>/<method>
        parts = [x for x in p.split("/") if x]
        api_method = parts[-1] if parts else ""
        try:
            params = json.loads(body.decode("utf-8")) if body else {}
        except Exception:
            params = {"_raw": body.decode("utf-8", "replace")}
        return telegram_result(api_method, params)

    if host in ("openrouter.ai", "integrate.api.nvidia.com", "api.deepseek.com"):
        try:
            params = json.loads(body.decode("utf-8")) if body else {}
        except Exception:
            params = {"_raw": body.decode("utf-8", "replace")}
        return ai_result(path, host, params)

    # Tally file uploads: serve a PNG for image URLs on the wildcard test host.
    if host.endswith(".example.com") and p.lower().endswith(".png"):
        record_call("GET", "", url=path, host=host)
        return 200, b"\x89PNG\r\n\x1a\n" + b"\x00" * 64

    record_call(method, body.decode("utf-8", "replace") if body else "", url=path, host=host)
    return 200, {"ok": True}


def recv_exact(sock, n):
    buf = b""
    while len(buf) < n:
        chunk = sock.recv(n - len(buf))
        if not chunk:
            break
        buf += chunk
    return buf


def read_http_request(sock):
    """Read one HTTP/1.x request from a connected socket."""
    data = b""
    while b"\r\n\r\n" not in data:
        chunk = sock.recv(4096)
        if not chunk:
            return None
        data += chunk
    head, rest = data.split(b"\r\n\r\n", 1)
    lines = head.decode("latin1").split("\r\n")
    request_line = lines[0].split(" ")
    method, path = request_line[0], request_line[1]
    headers = {}
    for ln in lines[1:]:
        if ":" in ln:
            k, v = ln.split(":", 1)
            headers[k.strip().lower()] = v.strip()
    body = rest
    if headers.get("transfer-encoding", "").lower() == "chunked":
        # Decode chunked body
        out = b""
        while True:
            while b"\r\n" not in body:
                chunk = sock.recv(4096)
                if not chunk:
                    break
                body += chunk
            size_line, body = body.split(b"\r\n", 1)
            size = int(size_line.split(b";")[0], 16)
            if size == 0:
                break
            while len(body) < size + 2:
                body += sock.recv(4096)
            out += body[:size]
            body = body[size + 2:]
        body = out
    else:
        length = int(headers.get("content-length", "0") or 0)
        while len(body) < length:
            chunk = sock.recv(min(65536, length - len(body)))
            if not chunk:
                break
            body += chunk
        body = body[:length]
    return method, path, headers, body


class ProxyHandler(socketserver.BaseRequestHandler):
    def handle(self):
        sock = self.request
        try:
            line = b""
            while b"\r\n\r\n" not in line:
                chunk = sock.recv(4096)
                if not chunk:
                    return
                line += chunk
            first = line.split(b"\r\n", 1)[0].decode("latin1")
            if not first.startswith("CONNECT "):
                return
            hostport = first.split(" ")[1]
            host = hostport.split(":")[0]
            sock.sendall(b"HTTP/1.1 200 Connection Established\r\n\r\n")
            ctx = self.server.ssl_ctx
            tlsock = ctx.wrap_socket(sock, server_side=True)
            req_host = host
            while True:
                try:
                    req = read_http_request(tlsock)
                except Exception:
                    break
                if req is None:
                    break
                method, path, headers, body = req
                req_host = headers.get("host", host).split(":")[0]
                status, payload = handle_api(req_host, method, path, headers, body)
                ctype = "application/json"
                if status == 204:
                    resp_body = b""
                elif isinstance(payload, bytes):
                    resp_body, ctype = payload, "image/png"
                else:
                    resp_body = json.dumps(payload).encode("utf-8")
                reason = "OK" if status == 200 else ("No Content" if status == 204 else "Error")
                resp = (
                    f"HTTP/1.1 {status} {reason}\r\n"
                    f"Content-Type: {ctype}\r\n"
                    f"Content-Length: {len(resp_body)}\r\n"
                    "Connection: close\r\n\r\n"
                ).encode("latin1") + resp_body
                tlsock.sendall(resp)
                break
        except Exception as e:
            print(f"proxy error: {e}", file=sys.stderr, flush=True)
        finally:
            try:
                sock.close()
            except Exception:
                pass


class ThreadingTCP(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True


class ControlHandler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def _send(self, code, obj):
        data = json.dumps(obj).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def _body(self):
        n = int(self.headers.get("content-length", "0") or 0)
        raw = self.rfile.read(n) if n else b""
        return json.loads(raw.decode("utf-8")) if raw else {}

    def do_GET(self):
        path = urllib.parse.urlsplit(self.path).path
        if path == "/health":
            self._send(200, {"ok": True})
        elif path == "/calls":
            q = urllib.parse.parse_qs(urllib.parse.urlsplit(self.path).query)
            method = q.get("method", [None])[0]
            with LOCK:
                calls = list(STATE["calls"])
            if method:
                calls = [c for c in calls if c["method"] == method]
            self._send(200, {"calls": calls})
        elif path == "/state":
            with LOCK:
                snap = {k: v for k, v in STATE.items()}
            self._send(200, snap)
        else:
            self._send(404, {"error": "not found"})

    def do_POST(self):
        path = urllib.parse.urlsplit(self.path).path
        body = self._body()
        if path == "/tally/submissions":
            with LOCK:
                STATE["submissions"].append(body)
            self._send(200, {"ok": True})
        elif path == "/telegram/update":
            with LOCK:
                upd = body
                upd["update_id"] = STATE["next_update_id"]
                STATE["next_update_id"] += 1
                STATE["updates"].append(upd)
            self._send(200, {"ok": True, "update_id": upd["update_id"]})
        elif path == "/ai/mode":
            with LOCK:
                STATE["ai_reply"] = body.get("reply", "CLEAN")
            self._send(200, {"ok": True})
        else:
            self._send(404, {"error": "not found"})


def main():
    if len(sys.argv) != 5:
        print("usage: mock_apis.py PROXY_PORT CONTROL_PORT CERT KEY", file=sys.stderr)
        sys.exit(2)
    proxy_port, control_port = int(sys.argv[1]), int(sys.argv[2])
    cert, key = sys.argv[3], sys.argv[4]

    ssl_ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ssl_ctx.load_cert_chain(certfile=cert, keyfile=key)

    proxy = ThreadingTCP(("127.0.0.1", proxy_port), ProxyHandler)
    proxy.ssl_ctx = ssl_ctx
    threading.Thread(target=proxy.serve_forever, daemon=True).start()

    control = http.server.ThreadingHTTPServer(("127.0.0.1", control_port), ControlHandler)
    print(f"mock apis listening: proxy={proxy_port} control={control_port}", flush=True)
    control.serve_forever()


if __name__ == "__main__":
    main()
