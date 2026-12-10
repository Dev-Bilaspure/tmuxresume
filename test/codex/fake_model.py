import json, sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

def sse(event, data):
    return f"event: {event}\ndata: {json.dumps(data)}\n\n".encode()

class Handler(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def log(self, msg):
        with open("/tmp/fake_model.log", "a") as f:
            f.write(msg + "\n")

    def do_GET(self):
        self.log(f"GET {self.path}")
        body = json.dumps({"object": "list", "data": [{"id": "fake-model", "object": "model"}], "models": []}).encode()
        self.send_response(200)
        self.send_header("content-type", "application/json")
        self.send_header("content-length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        n = int(self.headers.get("content-length", 0))
        req = json.loads(self.rfile.read(n) or b"{}")
        last = ""
        for item in req.get("input", []):
            for c in item.get("content", []) if isinstance(item.get("content"), list) else []:
                if c.get("type") in ("input_text", "text"):
                    last = c.get("text", "")
        self.log(f"POST {self.path} last_user={last[-80:]!r}")
        reply = f"Fake model reply to: {last[-60:]}"
        self.send_response(200)
        self.send_header("content-type", "text/event-stream")
        self.end_headers()
        self.wfile.write(sse("response.created", {"type": "response.created", "response": {"id": "resp_1"}}))
        self.wfile.write(sse("response.output_item.done", {"type": "response.output_item.done", "item": {
            "type": "message", "role": "assistant", "id": "msg_1",
            "content": [{"type": "output_text", "text": reply}]}}))
        self.wfile.write(sse("response.completed", {"type": "response.completed", "response": {
            "id": "resp_1", "usage": {"input_tokens": 1, "input_tokens_details": None, "output_tokens": 1,
                                      "output_tokens_details": None, "total_tokens": 2}}}))
        self.wfile.flush()

ThreadingHTTPServer(("127.0.0.1", 8080), Handler).serve_forever()
