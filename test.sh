#!/bin/sh
# Runs the package's tests with coverage: ./test.sh [binx test arguments]
#
# live_test.bx runs against a real S3 server in Docker: MinIO by default;
# RustFS with S3_SERVER=rustfs ./test.sh, and both with ./test.sh --all.
# wire_test.bx plays servers that are slow, broken or hostile, and what
# only AWS answers. No AWS account is needed.
#
# MinIO publishes no images any more: this one is built by Chainguard from
# its last source.
#
# The server listens on 127.0.0.1:23900, the pretend ones from 23910 on.
set -eu
cd "$(dirname "$0")"

if [ "${1:-}" = "--all" ]; then
  shift
  for s in minio rustfs; do
    echo "== $s"
    S3_SERVER=$s ./test.sh "$@" || exit 1
  done
  exit 0
fi

# A certificate for the TLS tests.
if [ ! -f testdata/tls/cert.pem ]; then
  mkdir -p testdata/tls
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 3650 -subj "/CN=localhost" \
    -addext "subjectAltName=DNS:localhost" -keyout testdata/tls/key.pem -out testdata/tls/cert.pem 2>/dev/null
fi

name=binx-s3-test
docker rm -fv "$name" >/dev/null 2>&1 || true
case "${S3_SERVER:-minio}" in
  minio)
    docker run -d --name "$name" -p 127.0.0.1:23900:9000 -e MINIO_ROOT_USER=binxtest -e MINIO_ROOT_PASSWORD=binxtest-local \
      cgr.dev/chainguard/minio:latest server /tmp/data >/dev/null
    ;;
  rustfs)
    docker run -d --name "$name" -p 127.0.0.1:23900:9000 -e RUSTFS_ACCESS_KEY=binxtest -e RUSTFS_SECRET_KEY=binxtest-local \
      "rustfs/rustfs:${RUSTFS_VERSION:-1.0.4}" >/dev/null
    ;;
  *)
    echo "test.sh: S3_SERVER is minio or rustfs" >&2
    exit 1
    ;;
esac

# KEEP=1 leaves the server running afterwards, to run single test files.
if [ -z "${KEEP:-}" ]; then
  trap 'docker rm -fv "$name" >/dev/null 2>&1' EXIT
fi

# Ready when it answers, even to refuse.
tries=0
until curl -s -o /dev/null http://127.0.0.1:23900/; do
  tries=$((tries + 1))
  if [ "$tries" -gt 60 ]; then
    echo "test.sh: the S3 server didn't start" >&2
    docker logs "$name" >&2
    exit 1
  fi
  sleep 1
done

# RustFS writes slowly: the test of 1,000 objects needs more than 10 seconds.
binx test --timeout 60 --coverage --min 100 "$@"

# A network that breaks, 200 different ways.
if [ $# -eq 0 ]; then
  binx test --seeds 200 --faults all --timeout 60 fault_test.bx
fi

# The example runs too, against the same server.
if [ $# -eq 0 ]; then
  (cd examples && AWS_ENDPOINT_URL_S3=http://127.0.0.1:23900 AWS_REGION=us-east-1 AWS_ACCESS_KEY_ID=binxtest AWS_SECRET_ACCESS_KEY=binxtest-local binx run factures.bx)
fi
