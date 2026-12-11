import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def sse(event, data):
    return f"event: {event}\ndata: {json.dumps(data)}\n\n".encode()


def last_user_text(req):
    for m in reversed(req.get("messages", [])):
        if m.get("role") != "user":
            continue
        content = m.get("content")
        if isinstance(content, str):
            return content
        for c in reversed(content or []):
            if c.get("type") == "text" and not c["text"].startswith("<"):
                return c["text"]
    return ""


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def log(self, msg):
        with open("/tmp/fake_model.log", "a") as f:
            f.write(msg + "\n")

    def reply_json(self, body):
        data = json.dumps(body).encode()
        self.send_response(200)
        self.send_header("content-type", "application/json")
        self.send_header("content-length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        self.log(f"GET {self.path}")
        self.reply_json({"data": [], "has_more": False})

    def do_POST(self):
        n = int(self.headers.get("content-length", 0))
        req = json.loads(self.rfile.read(n) or b"{}")
        if "count_tokens" in self.path:
            self.reply_json({"input_tokens": 10})
            return
        text = last_user_text(req)
        self.log(f"POST {self.path} stream={req.get('stream')} last_user={text[-60:]!r}")
        reply = f"Fake reply to: {text[-60:]}"
        usage = {"input_tokens": 1, "output_tokens": 1}
        msg = {"id": "msg_1", "type": "message", "role": "assistant", "model": req.get("model", "fake"),
               "content": [], "stop_reason": None, "stop_sequence": None, "usage": usage}
        if not req.get("stream"):
            msg["content"] = [{"type": "text", "text": reply}]
            msg["stop_reason"] = "end_turn"
            self.reply_json(msg)
            return
        self.send_response(200)
        self.send_header("content-type", "text/event-stream")
        self.end_headers()
        self.wfile.write(sse("message_start", {"type": "message_start", "message": msg}))
        self.wfile.write(sse("content_block_start", {"type": "content_block_start", "index": 0,
                                                     "content_block": {"type": "text", "text": ""}}))
        self.wfile.write(sse("content_block_delta", {"type": "content_block_delta", "index": 0,
                                                     "delta": {"type": "text_delta", "text": reply}}))
        self.wfile.write(sse("content_block_stop", {"type": "content_block_stop", "index": 0}))
        self.wfile.write(sse("message_delta", {"type": "message_delta",
                                               "delta": {"stop_reason": "end_turn", "stop_sequence": None},
                                               "usage": {"output_tokens": 1}}))
        self.wfile.write(sse("message_stop", {"type": "message_stop"}))
        self.wfile.flush()


ThreadingHTTPServer(("127.0.0.1", 8080), Handler).serve_forever()
