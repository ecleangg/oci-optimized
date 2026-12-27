#!/usr/bin/env bash
# Uploads a PDB, sends a Windows panic event (patches/0001) and a native crash's minidump (upstream's own path) to the
# running image, and checks their frames come back with function, file and line. Gets IMAGE_REF.
#
# app.pdb.gz is this program's PDB, built in debian:trixie-slim with clang and lld:
#   int sink;                                                    // line 1
#   __declspec(noinline) void crash_here(int x) {
#       sink = x;                                                // line 3
#   }
#   int entry(void) {
#       crash_here(1);                                           // line 6
#       return sink;
#   }
#   clang --target=x86_64-pc-windows-msvc -g -gcodeview -O1 -fdebug-compilation-dir=/src -c crash.c
#   lld-link /debug /entry:entry /subsystem:console /nodefaultlib /out:app.exe /pdb:app.pdb crash.obj
set -euo pipefail

ref="${IMAGE_REF:?IMAGE_REF}" dir="${0%/*}"
name="smoke-bugsink-pe-$$"
trap 'docker rm -f "$name" &> /dev/null || :' EXIT

docker run -d --name "$name" -e SECRET_KEY=smoke-test-only-0123456789-abcdefghijklmnopqrstuvwxyz-ABCDEFGHIJ \
  -e BASE_URL=http://localhost:8000 -e PHONEHOME=false -e MAX_EVENT_AGE_DAYS=30 "$ref" > /dev/null
docker cp "$dir/app.pdb.gz" "$name:/tmp/app.pdb.gz"
docker exec -i "$name" /usr/bin/python3 - < "$dir/pe_symbolication.py" || { docker logs "$name" >&2; exit 1; }
# MAX_EVENT_AGE_DAYS: the daily vacuum deletes an old event with its issue and keeps a fresh one.
docker exec -i "$name" /usr/bin/python3 - < "$dir/retention.py" || { docker logs "$name" >&2; exit 1; }
