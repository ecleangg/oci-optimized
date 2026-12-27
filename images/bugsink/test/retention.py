# Run by smoke.sh inside the image, after pe_symbolication.py: start.py's vacuum with MAX_EVENT_AGE_DAYS=30.
import json
import os
import subprocess
import sys
import time
import urllib.request
import uuid
from datetime import timedelta

import django

django.setup()

from django.utils import timezone  # noqa: E402

from events.models import Event  # noqa: E402
from issues.models import Issue  # noqa: E402
from projects.models import Project  # noqa: E402
from teams.models import Team  # noqa: E402

project = Project.objects.create(name="retention", slug="retention", team=Team.objects.create(name="retention"))


def send(kind):
    event_id = uuid.uuid4().hex
    event = json.dumps({
        "event_id": event_id, "timestamp": time.time(), "platform": "python",
        "exception": {"values": [{"type": kind, "value": "smoke"}]},
    }).encode()
    body = b"\n".join([
        json.dumps({"event_id": event_id}).encode(),
        json.dumps({"type": "event", "length": len(event)}).encode(), event, b"",
    ])
    auth = {"X-Sentry-Auth": f"Sentry sentry_version=7, sentry_key={project.sentry_key.hex}"}
    urllib.request.urlopen(
        urllib.request.Request(f"http://localhost:8000/api/{project.id}/envelope/", body, auth), timeout=30).read()
    for _ in range(120):
        stored = Event.objects.filter(project=project, event_id=event_id).first()
        if stored:
            return stored
        time.sleep(0.5)
    raise SystemExit(f"timed out waiting for {kind}")


old, fresh = send("Old"), send("Fresh")
then = timezone.now() - timedelta(days=31)
Event.objects.filter(pk=old.pk).update(digested_at=then)
Issue.objects.filter(pk=old.issue_id).update(last_seen=then)

if b"retention" not in b" ".join(open(f"/proc/{p}/cmdline", "rb").read() for p in os.listdir("/proc") if p.isdigit()):
    raise SystemExit("the daily process does not run")
subprocess.run([sys.executable, "/app/start.py", "vacuum"], check=True)

events = set(Event.objects.filter(project=project).values_list("pk", flat=True))
issues = set(Issue.objects.filter(project=project).values_list("pk", flat=True))
if events != {fresh.pk} or issues != {fresh.issue_id}:
    raise SystemExit(f"wrong events or issues left: {events}, {issues}")
print("bugsink retention smoke passed")
