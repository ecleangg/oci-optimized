
# --- eclean: appended to docker.py.template at build time ---------------------------------------------------------
# Read-only rootfs: everything written lives under /data (upstream keeps the queue, the ingest store and the wake-up
# calls under /tmp). They stay together, so a restart keeps queued events with their ingested payloads.
DATABASES["snappea"]["NAME"] = os.getenv("SNAPPEA_DATABASE_PATH", "/data/snappea.sqlite3")
BUGSINK["INGEST_STORE_BASE_DIR"] = os.getenv("INGEST_STORE_BASE_DIR", "/data/ingestion")
SNAPPEA["WAKEUP_CALLS_DIR"] = os.getenv("SNAPPEA_WAKEUP_CALLS_DIR", "/data/snappea.wakeup")

# Static files are collected at build time; at run time serve only those (no finders, no source directories).
STATIC_ROOT = "/app/static"
if not os.getenv("COLLECTSTATIC"):
    WHITENOISE_USE_FINDERS = False
    STATICFILES_DIRS = []
