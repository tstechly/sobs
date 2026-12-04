#!/usr/bin/env bash
# Run the PR jobs from .github/workflows/ci.yml locally.
# Usage: ci-local.sh [repo-dir] [job...]
# Jobs (default: all): audit rum lint build smoke e2e
# ponytail: commands are copied from ci.yml by hand; update both when CI changes.

# A job name wins over a directory of the same name (use ./name for the directory).
case $1 in
    ''|audit|rum|lint|build|smoke|e2e) repo=$(git rev-parse --show-toplevel) || exit 1 ;;
    *) if [ -d "$1" ]; then repo=$1; shift; else repo=$(git rev-parse --show-toplevel) || exit 1; fi ;;
esac
cd "$repo" || exit 1
jobs=${*:-audit rum lint build smoke e2e}
for j in $jobs; do
    case $j in audit|rum|lint|build|smoke|e2e) ;; *) echo "unknown job: $j" >&2; exit 2 ;; esac
done

tmp=$(mktemp -d) || exit 1
smoke_name=sobs-ci-smoke-$$
cleanup() {
    docker rm -f "$smoke_name" >/dev/null 2>&1
    rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

case " $jobs " in
    *" build "*|*" smoke "*|*" e2e "*)
        docker info >/dev/null 2>&1 || { echo "Docker is not running" >&2; exit 1; } ;;
esac

npm_ok=0
case " $jobs " in
    *" audit "*|*" rum "*|*" lint "*)
        case $(node -v) in v22.*) ;; *) echo "WARNING: CI uses Node 22, you have $(node -v)" ;; esac
        npm ci || npm_ok=1 ;;
esac

job_audit() {
    [ "$npm_ok" = 0 ] && npm audit --omit=dev --audit-level=high
}

job_rum() {
    [ "$npm_ok" = 0 ] || return 1
    npm run typecheck:rum
    # Only present on branches that have the UI kit.
    if grep -q '"test:ui"' package.json; then npm run test:ui; fi
    npm run build:rum
    test -f static/rum.min.js
    test -f static/rum.min.js.map
    test -f static/rum.js.map
}

job_lint() {
    [ "$npm_ok" = 0 ] || return 1
    uv venv --python 3.14 "$tmp/venv"
    . "$tmp/venv/bin/activate"
    uv pip install black==26.5.1 isort==8.0.1 flake8==7.3.0 djlint==1.43.2
    python scripts/check_version_pins.py
    black --check scripts/ examples/
    isort --check-only scripts/ examples/
    flake8 scripts/ examples/
    python scripts/run_djlint.py --check --lint templates
    npm run lint:examples
}

# Dockerfile.ci is amd64-only and its toolchain unpack fails under emulation on Apple Silicon.
# There, run the same checks natively in Dockerfile.capture (arm64).
# ponytail: test chain copied from Dockerfile.ci; update both together.
job_build() {
    if [ "$(docker version --format '{{.Server.Arch}}')" = amd64 ]; then
        # untested: no amd64 host tried.
        # Dockerfile.ci hardcodes the CI cluster's Go proxy; swap in the public one.
        sed -e 's#GOPROXY=http://athens[^ ]*#GOPROXY=https://proxy.golang.org,direct#' \
            -e 's#GOSUMDB=off#GOSUMDB=sum.golang.org#' Dockerfile.ci > "$tmp/Dockerfile.ci"
        docker buildx build --progress=plain -f "$tmp/Dockerfile.ci" --output type=cacheonly .
    else
        echo "NOTE: running natively via Dockerfile.capture, not CI's amd64 Dockerfile.ci"
        docker buildx build --load --progress=plain -f Dockerfile.capture -t sobs-build:ci-local .
        docker run --rm -e GOCOVERDIR=/tmp/gocoverdir sobs-build:ci-local bash -ec '
            unformatted=$(gofmt -l .)
            if [ -n "$unformatted" ]; then echo "not gofmt-clean: $unformatted"; exit 1; fi
            mkdir -p "$GOCOVERDIR"
            go test -p 2 -count=1 -cover -covermode=atomic ./... -args -test.gocoverdir="$GOCOVERDIR"
            SOBS_CHDB_MAX_SERVER_MB=0 SOBS_GOCOVER=1 go test -tags chdb -run TestGoldenCorpus -v ./goldenreplay/...
            SOBS_CHDB_MAX_SERVER_MB=0 go test -tags chdb -count=1 -run "TestBuilderSQLExecutes|TestOTLPIngestRoundTrip" ./cmd/sobs/
            SOBS_CHDB_MAX_SERVER_MB=0 go test -tags chdb -count=1 -run TraceExplore ./cmd/sobs/
            ./coverage_gate.sh "$GOCOVERDIR"'
    fi
}

job_smoke() {
    docker build -f Dockerfile.go -t sobs:ci-local .
    # Random host port, so a local collector on 4317 cannot answer instead.
    docker run -d --name "$smoke_name" -p 127.0.0.1::4317 sobs:ci-local
    trap 'docker logs "$smoke_name"' EXIT
    base="http://$(docker port "$smoke_name" 4317/tcp)"
    for _ in $(seq 1 30); do
        curl -fsS "$base/health" >/dev/null 2>&1 && break
        sleep 2
    done
    for path in /health /health/db /api/reports /; do
        code=$(curl -s -o "$tmp/body" -w '%{http_code}' "$base$path")
        echo "  $path -> $code"
        test "$code" = 200
        if [ "$path" = /api/reports ]; then test "$(cat "$tmp/body")" = "[]"; fi
    done
}

# The build also runs the tests, but that step can be CACHED, so run them again.
job_e2e() {
    docker buildx build --load --progress=plain -f Dockerfile.e2e -t sobs-e2e:ci-local .
    docker run --rm sobs-e2e:ci-local npx playwright test
}

summary=""
failed=0
for j in $jobs; do
    printf '\n===== %s =====\n' "$j"
    # Not inside if/||: bash would silently disable set -e in the job.
    ( set -e; "job_$j" )
    if [ $? = 0 ]; then
        summary="$summary
PASS  $j"
    else
        summary="$summary
FAIL  $j"
        failed=1
    fi
done

printf '\n===== summary (%s) =====%s\n' "$repo" "$summary"
dirty=$(git status --short)
if [ -n "$dirty" ]; then
    printf '\nWorking tree has changes (the rum build rewrites static/rum*). Check before committing:\n%s\n' "$dirty"
fi
exit $failed
