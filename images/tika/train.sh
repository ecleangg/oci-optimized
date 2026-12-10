#!/usr/bin/env bash
# Build-time training run: starts the server with dynamic AppCDS dumping on, parses one file of each common kind so
# the parser JVM loads its classes, then stops it so /opt/tika/{server,child}.jsa are written.
set -euo pipefail
cd /opt/tika

# The training config differs from the real one only in recording instead of reading the child archive (the parser
# JVM is killed, not exited, by the server, so its archive is dumped with jcmd while it is warm).
cfg="$(< tika-config.json)"
printf '%s\n' "${cfg//-XX:SharedArchiveFile=\/opt\/tika\/child.jsa/-XX:+RecordDynamicDumpInfo}" > /tmp/train.json

java "-XX:ArchiveClassesAtExit=/opt/tika/server.jsa" -jar /opt/tika/tika-server.jar -c /tmp/train.json -h 127.0.0.1 &
pid=$!
for _ in {1..300}; do
  { exec 3<> /dev/tcp/127.0.0.1/9998; } 2> /dev/null && break
  sleep 0.2
done
exec 3>&-
for f in /train/*; do
  curl -fsS -X PUT --data-binary "@$f" -H 'Accept: text/plain' http://127.0.0.1:9998/tika
  curl -fsS -X PUT --data-binary "@$f" http://127.0.0.1:9998/rmeta > /dev/null
done
for c in /proc/[0-9]*/cmdline; do
  [[ "$(< "$c")" == *-DpipesClientId=0* ]] 2> /dev/null || continue
  c="${c#/proc/}"; jcmd "${c%/cmdline}" VM.cds dynamic_dump /opt/tika/child.jsa
  break
done
kill -TERM "$pid"
wait "$pid" || [[ $? == 143 ]]
[[ -s server.jsa && -s child.jsa ]]
