# Receives the messages of a webhook, checks that they are from Taskpro, and prints what has happened.
# Needs Python 3.9 and nothing else. Set before: SECRET (whsec_…, shown when the webhook was made) and PORT.
import base64, hashlib, hmac, json, os, time
from http.server import BaseHTTPRequestHandler, HTTPServer

key = base64.b64decode(os.environ["SECRET"].removeprefix("whsec_"))
seen = set()  # a real program keeps this in its database


def is_genuine(headers, body):
    moment = headers.get("webhook-timestamp", "")
    if not moment.isdecimal() or abs(time.time() - int(moment)) > 300:  # an old message that somebody sends again
        return False
    signed = f"{headers.get('webhook-id', '')}.{moment}.".encode() + body
    right = b"v1," + base64.b64encode(hmac.new(key, signed, hashlib.sha256).digest())
    # There are two signatures on the day after a new secret was made. One has to be right.
    return any(hmac.compare_digest(right, s.encode()) for s in headers.get("webhook-signature", "").split(" "))


class Receiver(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        genuine = is_genuine(self.headers, body)
        self.send_response(204 if genuine else 401)
        self.end_headers()  # answer first: after 10 seconds Taskpro counts the message as lost
        if genuine and self.headers["webhook-id"] not in seen:  # a message can come twice
            seen.add(self.headers["webhook-id"])
            message = json.loads(body)
            print(message["type"], json.dumps(message["data"].get("task")), flush=True)


HTTPServer(("127.0.0.1", int(os.environ["PORT"])), Receiver).serve_forever()
