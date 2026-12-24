# Run by smoke.sh inside the image: the upload API, ingest and snappea's digest, as sentry-cli and sentry-rust use them.
import gzip
import hashlib
import json
import time
import urllib.error
import urllib.request
import uuid

import django

django.setup()

from bsmain.models import AuthToken  # noqa: E402
from events.models import Event  # noqa: E402
from projects.models import Project  # noqa: E402
from teams.models import Team  # noqa: E402

BASE = "http://localhost:8000"
DEBUG_ID = "41a0aa00-f53a-ccee-4c4c-44205044422e-1"


def wait(what, probe):
    for _ in range(120):
        result = probe()
        if result:
            return result
        time.sleep(0.5)
    raise SystemExit(f"timed out waiting for {what}")


def serving():
    try:
        return urllib.request.urlopen(f"{BASE}/accounts/login/", timeout=2).status == 200
    except (urllib.error.URLError, ConnectionError):
        return False


def post(path, body, headers):
    return urllib.request.urlopen(urllib.request.Request(BASE + path, body, headers), timeout=30).read()


wait("the server", serving)
project = Project.objects.create(name="smoke", slug="smoke", team=Team.objects.create(name="smoke"))
token = AuthToken.objects.create(debug_files_upload=True).token
auth = {"Authorization": f"Bearer {token}"}

with gzip.open("/tmp/app.pdb.gz") as f:
    pdb = f.read()
sha1 = hashlib.sha1(pdb).hexdigest()
chunk = (
    f'--x\r\nContent-Disposition: form-data; name="file"; filename="{sha1}"\r\n\r\n'.encode() + pdb + b"\r\n--x--\r\n"
)
post("/api/0/organizations/smoke/chunk-upload/", chunk, auth | {"Content-Type": "multipart/form-data; boundary=x"})
wanted = json.dumps({sha1: {"name": "app.pdb", "debug_id": DEBUG_ID, "chunks": [sha1]}}).encode()
wait("the PDB", lambda: json.loads(
    post("/api/0/projects/smoke/smoke/files/difs/assemble/", wanted, auth))[sha1]["state"] == "ok")

# sentry-rust 0.49 on Windows without the PDB beside the program: addresses only, oldest first (the caller's is a
# return address), and a "symbolic" image that names its debug id "id".
base = 0x7FF600000000
event_id = uuid.uuid4().hex
event = json.dumps({
    "event_id": event_id, "timestamp": time.time(), "platform": "native", "level": "fatal",
    "exception": {"values": [{"type": "panic", "value": "smoke", "stacktrace": {"frames": [
        {"function": "<unknown>", "instruction_addr": hex(base + 0x101E)},
        {"function": "<unknown>", "instruction_addr": hex(base + 0x1000)},
    ]}}]},
    "debug_meta": {"images": [{
        "type": "symbolic", "name": "C:\\Program Files\\app\\app.exe", "image_addr": hex(base), "image_size": 0x10000,
        "id": DEBUG_ID, "debug_file": "C:\\src\\app.pdb",
    }]},
}).encode()
envelope = b"\n".join([
    json.dumps({"event_id": event_id}).encode(),
    json.dumps({"type": "event", "length": len(event)}).encode(), event, b"",
])
post(f"/api/{project.id}/envelope/", envelope,
     {"X-Sentry-Auth": f"Sentry sentry_version=7, sentry_key={project.sentry_key.hex}"})

stored = wait("the event", lambda: Event.objects.filter(project=project).first())
frames = stored.get_parsed_data()["exception"]["values"][0]["stacktrace"]["frames"]
got = [(f["function"], (f.get("filename") or "").replace("\\", "/").rsplit("/", 1)[-1], f.get("lineno")) for f in frames]
if got != [("entry()", "crash.c", 6), ("crash_here(int)", "crash.c", 3)]:
    raise SystemExit(f"frames are not symbolicated: {got}")
print("bugsink PE symbolication smoke passed")
