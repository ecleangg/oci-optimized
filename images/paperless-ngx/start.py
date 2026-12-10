"""PID 1 without s6-overlay: prepare (folders, checks, migrations, superuser), then run the web server and one
celery worker with its beat scheduler embedded. Exits when either dies; SIGTERM/SIGINT go to both."""
import os
import signal
import subprocess
import sys

SRC = "/usr/src/paperless/src"
FILE_SKIP = {"PAPERLESS_OCR_SKIP_ARCHIVE_FILE", "PAPERLESS_MODEL_FILE"}


def secrets_from_files():
    """PAPERLESS_<NAME>_FILE=/path sets PAPERLESS_<NAME> to the file's content (s6's init-env-file)."""
    for key in [k for k in os.environ if k.startswith("PAPERLESS_") and k.endswith("_FILE")]:
        if key in FILE_SKIP:
            continue
        try:
            with open(os.environ[key]) as f:
                os.environ[key[:-5]] = f.read()
        except OSError as e:
            print(f"[start] cannot read {key}: {e}", file=sys.stderr)


def folders():
    env = os.environ
    data = env.get("PAPERLESS_DATA_DIR", "/usr/src/paperless/data")
    media = env.get("PAPERLESS_MEDIA_ROOT", "/usr/src/paperless/media")
    for d in (
        "/usr/src/paperless/export", data, f"{data}/index", media, f"{media}/documents/originals",
        f"{media}/documents/thumbnails", env.get("PAPERLESS_CONSUMPTION_DIR", "/usr/src/paperless/consume"),
        env.get("PAPERLESS_SCRATCH_DIR", "/tmp/paperless"),
    ):
        try:
            os.makedirs(d, exist_ok=True)
        except OSError as e:
            print(f"[start] WARNING: cannot create {d}: {e}", file=sys.stderr)
    return data


def prepare(data):
    import fcntl

    sys.path.insert(0, SRC)
    os.environ.setdefault("DJANGO_SETTINGS_MODULE", "paperless.settings")
    import django
    from django.core.management import call_command

    django.setup()
    call_command("check")
    call_command("check", "paperless", tags=["compatibility"])
    with open(f"{data}/migration_lock", "w") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        call_command("migrate", skip_checks=True, interactive=False)
    if os.environ.get("PAPERLESS_ADMIN_USER"):
        call_command("manage_superuser")
    if os.environ.get("PAPERLESS_AI_ENABLED", "").lower() in ("1", "true", "yes", "on"):
        call_command("document_llmindex", "migrate")


def main():
    secrets_from_files()
    data = folders()
    os.chdir(SRC)
    if subprocess.call([sys.executable, __file__, "prepare", data]):
        return 1

    env = os.environ
    env.setdefault("GRANIAN_HOST", env.get("PAPERLESS_BIND_ADDR", "::"))
    env.setdefault("GRANIAN_PORT", env.get("PAPERLESS_PORT", "8000"))
    env.setdefault("GRANIAN_WORKERS", env.get("PAPERLESS_WEBSERVER_WORKERS", "1"))
    if env.get("PAPERLESS_FORCE_SCRIPT_NAME"):
        env.setdefault("GRANIAN_URL_PATH_PREFIX", env["PAPERLESS_FORCE_SCRIPT_NAME"])
    kids = {
        subprocess.Popen(
            ["granian", "--interface", "asginl", "--ws", "--loop", "uvloop", "paperless.asgi:application"],
        ).pid,
        subprocess.Popen(
            ["celery", "--skip-checks", "--app", "paperless", "worker", "--beat", "--loglevel", "INFO",
             "--without-mingle", "--without-gossip"],
        ).pid,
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
    if sys.argv[1:2] == ["prepare"]:
        prepare(sys.argv[2])
    else:
        sys.exit(main())
