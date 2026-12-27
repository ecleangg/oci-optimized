# Run by smoke.sh inside the image: the upload API, ingest and snappea's digest, as sentry-cli and sentry-rust use them.
import gzip
import hashlib
import json
import struct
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
# A native crash, as desktop-app sends one: an event and a minidump of the same program in one envelope. The dump is
# built here (x86-64: system, one thread, one module, the exception): it stops in crash_here, its stack holds the
# return into entry, and the module's debug record names app.pdb.
def minidump():
    out = bytearray(32 + 4 * 12)

    def put(data):
        out.extend(bytes(-len(out) % 8))
        at = len(out)
        out.extend(data)
        return at

    context = bytearray(0x4D0)
    struct.pack_into("<I", context, 0x30, 0x10000B)  # CONTEXT_AMD64 | control | integer
    stack_at = 0x10000
    struct.pack_into("<Q", context, 0x98, stack_at)  # rsp
    struct.pack_into("<Q", context, 0xF8, base + 0x1000)  # rip
    context_rva = put(context)
    stack = struct.pack("<Q", base + 0x101E) + bytes(56)
    stack_rva = put(stack)
    guid = uuid.UUID(DEBUG_ID.rsplit("-", 1)[0]).bytes_le
    record = b"RSDS" + guid + struct.pack("<I", 1) + b"app.pdb\0"
    record_rva = put(record)
    name = "app.exe".encode("utf-16-le")
    name_rva = put(struct.pack("<I", len(name)) + name + b"\0\0")

    system = struct.pack("<HHHBBIIIIIHH", 9, 6, 0, 4, 1, 10, 0, 26100, 2, 0, 0, 0) + bytes(24)
    thread = struct.pack("<IIIIIQQIIII", 1, 7, 0, 0, 0, 0, stack_at, len(stack), stack_rva, len(context), context_rva)
    module = struct.pack("<QIIII", base, 0x10000, 0, 0, name_rva) + bytes(52)
    module += struct.pack("<IIIIQQ", len(record), record_rva, 0, 0, 0, 0)
    exception = struct.pack("<IIIIQQII", 7, 0, 0xC0000005, 0, 0, base + 0x1000, 0, 0) + bytes(120)
    exception += struct.pack("<II", len(context), context_rva)
    streams = [(7, system), (3, struct.pack("<I", 1) + thread), (4, struct.pack("<I", 1) + module), (6, exception)]
    for index, (kind, data) in enumerate(streams):
        struct.pack_into("<III", out, 32 + index * 12, kind, len(data), put(data))
    struct.pack_into("<IIIIIIQ", out, 0, 0x504D444D, 0xA793, len(streams), 32, 0, int(time.time()), 0)
    return bytes(out)


event_id = uuid.uuid4().hex
event = json.dumps({"event_id": event_id, "platform": "native", "level": "fatal"}).encode()
dump = minidump()
envelope = b"\n".join([
    json.dumps({"event_id": event_id}).encode(),
    json.dumps({"type": "event", "length": len(event)}).encode(), event,
    json.dumps({"type": "attachment", "length": len(dump), "filename": "app.dmp",
                "attachment_type": "event.minidump"}).encode(), dump, b"",
])
post(f"/api/{project.id}/envelope/", envelope,
     {"X-Sentry-Auth": f"Sentry sentry_version=7, sentry_key={project.sentry_key.hex}"})

stored = wait("the crash", lambda: Event.objects.filter(project=project, event_id=event_id).first())
frames = stored.get_parsed_data()["exception"]["values"][0]["stacktrace"]["frames"]
got = [(f.get("function"), (f.get("filename") or "").replace("\\", "/").rsplit("/", 1)[-1], f.get("lineno"))
       for f in frames]
if got[-2:] != [("entry()", "crash.c", 6), ("crash_here(int)", "crash.c", 3)]:
    raise SystemExit(f"the minidump's frames are not symbolicated: {got}")
print("bugsink PE symbolication smoke passed")
