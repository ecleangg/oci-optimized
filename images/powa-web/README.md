# powa-web

PoWA web UI 5.3.2 on musl Python 3.15 (https://github.com/powa-team/powa-web). Compared with `powateam/powa-web:5.3.1`.

## Differences from upstream

- The final image is `scratch` plus a hand-picked rootfs: Python, a trimmed stdlib, libpq, libssl, libcrypto, zlib and musl. No shell, apk, pip, setuptools or wheel. This is for size (and attack surface).
- Python extension modules not needed are removed (curses, sqlite, dbm, ctypes, lzma, bz2, tkinter, tests).
- psycopg2 is built against the system libpq so it shares libssl with Python's `ssl` module, instead of psycopg2-binary's bundled copies. SQLAlchemy is pinned below 2, as upstream does.
- Bytecode is precompiled and shipped, because the root can be read-only (`PYTHONDONTWRITEBYTECODE=1`).
- Runs as uid/gid 65534. No setuid files. No `HEALTHCHECK`.
- Default `/etc/powa-web.conf` has the same server entry as upstream, but `cookie_secret` is random on each start unless `POWA_COOKIE_SECRET` is set. No default secret is published.

## Using it

- Port 8888. `/` answers 302 and `/login/` 403 until you log in, so check for a 2xx or 3xx on `/`.
- Mount your own config and pass `--config=<file>` as with upstream. The file is read as Python.
- Set `POWA_COOKIE_SECRET` if sessions must survive restarts or you run several replicas (only applies to the default config).
- There is no shell, so `docker exec ... sh` does not work.

## Security exceptions

None: there is no `.trivyignore`.
