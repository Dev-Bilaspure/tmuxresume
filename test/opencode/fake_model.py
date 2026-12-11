import json, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def last_user_text(req):
    for m in reversed(req.get("messages", [])):
        if m.get("role") != "user":
            continue
        content = m.get("content")
        if isinstance(content, str):
            return content
        for c in content or []:
            if c.get("type") == "text" and not c["text"].lstrip().startswith("<"):
                return c["text"]
    return ""


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def log(self, msg):
        with open("/tmp/fake_model.log", "a") as f:
            f.write(msg + "\n")

    def do_GET(self):
        self.log(f"GET {self.path}")
        body = json.dumps({"object": "list", "data": [{"id": "fake-model", "object": "model"}]}).encode()
        self.send_response(200)
        self.send_header("content-type", "application/json")
        self.send_header("content-length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        n = int(self.headers.get("content-length", 0))
        req = json.loads(self.rfile.read(n) or b"{}")
        text = last_user_text(req)
        self.log(f"POST {self.path} stream={req.get('stream')} last_user={text[-60:]!r}")
        reply = f"Fake reply to: {text[:60]}"
        base = {"id": "c1", "object": "chat.completion.chunk", "created": int(time.time()), "model": "fake-model"}
        if not req.get("stream"):
            body = json.dumps({**base, "object": "chat.completion", "choices": [
                {"index": 0, "message": {"role": "assistant", "content": reply}, "finish_reason": "stop"}],
                "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}}).encode()
            self.send_response(200)
            self.send_header("content-type", "application/json")
            self.send_header("content-length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return
        self.send_response(200)
        self.send_header("content-type", "text/event-stream")
        self.end_headers()
        for delta, finish in (({"role": "assistant", "content": reply}, None), ({}, "stop")):
            chunk = {**base, "choices": [{"index": 0, "delta": delta, "finish_reason": finish}]}
            self.wfile.write(f"data: {json.dumps(chunk)}\n\n".encode())
        usage = {**base, "choices": [], "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}}
        self.wfile.write(f"data: {json.dumps(usage)}\n\ndata: [DONE]\n\n".encode())
        self.wfile.flush()


ThreadingHTTPServer(("127.0.0.1", 8080), Handler).serve_forever()
