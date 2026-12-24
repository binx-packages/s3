#!/bin/sh
# The benchmark: BinX (default, then tuned) and the AWS SDKs for Go (v2)
# and Rust, against a stand-in server on 127.0.0.1:23990 that answers from memory.
# For each: the speed, then the client's own processor time and memory.
set -eu
cd "$(dirname "$0")"
mkdir -p data
(cd go && go build -o ../data/server ./server && go build -o ../data/goclient ./client)
(cd rust && cargo build --release -q && cp target/release/s3bench ../data/rustclient)
binx build client.bx -o data/binx >/dev/null
binx build --unchecked client.bx -o data/binx-tuned >/dev/null

file=data/256mb
[ -f "$file" ] || head -c 268435456 /dev/urandom > "$file"

data/server &
server=$!
trap 'kill $server; rm -f data/down' EXIT
sleep 2

for work in put get get16 list "download data/down" "upload $file"; do
  echo "== $work"
  for client in goclient rustclient binx binx-tuned; do
    # Tuned, uploads also leave the body's SHA-256 out (sign_bodies: false).
    case "$client $work" in
      "binx-tuned upload "*) work="upload-unsigned $file" ;;
    esac
    printf '%-11s ' "$client"
    # shellcheck disable=SC2086
    /usr/bin/time -l "data/$client" $work 2>data/time | tr '\n' ' '
    awk '/ real / { printf "| %.2f s of processor ", $3 + $5 } /maximum resident/ { printf "| %d MB\n", $1 / 1048576 }' data/time
  done
done
