"""PID 1 without a shell: prepare (checks, migrations, first user), then run gunicorn and snappea.

Replaces upstream's `monofy ... && ... ||| ...`. Exits when either process dies, forwards SIGTERM/SIGINT to both
and waits for them (snappea finishes its queued tasks first).
"""
import os
import signal
import subprocess
import sys


def prepare():
    import django
    from django.core.management import call_command

    django.setup()
    call_command("check", deploy=True, fail_level="WARNING")
    call_command("migrate", "snappea", database="snappea", interactive=False)
    call_command("migrate", interactive=False)
    call_command("prestart")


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
    if sys.argv[1:] == ["prepare"]:
        prepare()
    else:
        sys.exit(main())
