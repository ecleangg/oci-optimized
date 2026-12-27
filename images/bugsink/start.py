"""PID 1 without a shell: prepare (checks, migrations, first user), then run gunicorn and snappea.

Replaces upstream's `monofy ... && ... ||| ...`. Exits when either process dies, forwards SIGTERM/SIGINT to both
and waits for them (snappea finishes its queued tasks first). With MAX_EVENT_AGE_DAYS set, a third process deletes older
events once a day: upstream has the setting and the command, but nothing that runs it.
"""
import os
import signal
import subprocess
import sys
import time


def prepare():
    import django
    from django.core.management import call_command

    django.setup()
    call_command("check", deploy=True, fail_level="WARNING")
    call_command("migrate", "snappea", database="snappea", interactive=False)
    call_command("migrate", interactive=False)
    call_command("prestart")


def vacuum():
    import django
    from django.core.management import call_command

    django.setup()
    days = int(os.environ["MAX_EVENT_AGE_DAYS"])
    # An issue without events still shows its last one's message, so it goes too. Not --files: it drops debug files
    # unused for 90 days, which older releases still need.
    call_command("vacuum", old_events=True, orphaned_issues=True, orphaned_issue_max_days=days, eventless_issuetags=True,
                 tags=True, ingest_dir=True)


def retention():
    # Daily at 03:40 UTC, in a child, so nothing holds Django in memory between runs. A failed run is tried again the
    # next day.
    while True:
        time.sleep(86400 - (time.time() - 13200) % 86400)
        if subprocess.call([sys.executable, __file__, "vacuum"]):
            print("start: the vacuum failed, trying again at the next 03:40 UTC", flush=True)


def main():
    # A child, so the long-lived PID 1 never holds Django in memory.
    if subprocess.call([sys.executable, __file__, "prepare"]):
        return 1

    env = os.environ
    workers = env.get("WEB_CONCURRENCY") or str(min(os.cpu_count() or 1, 2))
    kids = {
        subprocess.Popen([
            sys.executable, "-m", "gunicorn", "--config", "/app/site/bugsink/gunicorn.docker.conf.py",
            "--bind", f"0.0.0.0:{env.get('PORT', '8000')}", "--workers", workers,
            "--worker-tmp-dir", "/dev/shm", "--access-logfile", "-", "bugsink.wsgi",
        ]).pid,
        subprocess.Popen([sys.executable, "-m", "bugsink.scripts.runsnappea"]).pid,
    }
    if env.get("MAX_EVENT_AGE_DAYS"):
        kids.add(subprocess.Popen([sys.executable, __file__, "retention"]).pid)
    stopping = False
    code = 0

    def stop(sig, _frame):
        nonlocal stopping
        stopping = True
        for pid in kids:
            try:
                os.kill(pid, sig)
            except ProcessLookupError:
                pass

    signal.signal(signal.SIGTERM, stop)
    signal.signal(signal.SIGINT, stop)
    while kids:
        pid, status = os.wait()
        if pid in kids:
            kids.discard(pid)
            if not stopping:
                code = os.waitstatus_to_exitcode(status) or 1
                stop(signal.SIGTERM, None)
    return code


if __name__ == "__main__":
    if sys.argv[1:] in (["prepare"], ["vacuum"], ["retention"]):
        globals()[sys.argv[1]]()
    else:
        sys.exit(main())
