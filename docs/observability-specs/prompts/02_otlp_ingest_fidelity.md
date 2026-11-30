# Prompt 02 — OTLP ingest fidelity (two PRs)

The spec ships as **two independent PRs**. Run Prompt A first: it unblocks spec 01's `apm`
condition type and specs 03/07/08. Paste each prompt into a fresh coding-agent session at the
repo root.

---

## Prompt A — span fidelity (T18)

You are implementing **PR A** of `docs/observability-specs/specs/02_otlp_ingest_fidelity.md` in the
SOBS repo (Go server in `go/cmd/sobs`, embedded chDB). Read the spec's "constraint" section
and "PR A" section first. They are the source of truth.

**Goal:** OTLP spans keep their real kind, status message, trace state, scope, events, and
links. Logs keep scope name/version. The synthetic exception log row uses the span's
`exception` event when there is one.

**Hard constraints:**
- **Golden corpus.** `go/goldenreplay` byte-diffs every captured route against
  `go/testdata/golden.tar.gz`. The spec predicts **no** captured byte changes. If replay
  disagrees, change the code to keep the old bytes (e.g. keep the `span.kind` attribute
  verbatim rather than upper-casing it). Re-capture only if the diff is the point of the
  change, and list every changed route in the PR. Never hand-edit `golden.tar.gz`. Don't touch
  `templates/base.html`.
- **No DDL.** `ensureSchema` (`go/cmd/sobs/schema.go`) is a no-op on existing stores and on the
  golden fixture. All the columns you need already exist on `otel_traces`/`otel_logs`. Add
  nothing to `schema.sql`.
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %). New code needs tests in the same PR.
- **No new dependencies.** No refactors beyond the functions named.
- Locate code by **function name**: `ingestOTLPTraces`, `ingestOTLPLogs`, `otlpScopeAttrs`,
  `otlpHexID`, `otlpStringifyAttrs` (`go/cmd/sobs/otlp_ingest.go`), `insertRowsNormalized`
  (`mutation_helpers.go`), and `storetest.FakeDB.Inserts`
  (`go/internal/store/storetest/fake.go`).
- **chdb tests only run in CI if listed.** `Dockerfile.ci` runs `-tags chdb` only for
  `./goldenreplay/...`, unless spec 00 already added a `./cmd/sobs/` line. Extend that line's
  `-run` regex, or add the line.
- **No local libchdb?** It is a Linux `.so`; see `go/CHDB_PIN.md` and `versions.env`. Run the
  chdb steps in the local-only `Dockerfile.capture` image (native arm64; `docker run` with
  `go/testdata` bind-mounted, see its header comment) or in CI. If you can't run them, open the
  PR as a draft and say exactly which commands didn't run.

**Steps:**
1. Add `otlpSpanKind(kind, attrFallback)` and `otlpScopeNameVersion(so)` to `otlp_ingest.go`,
   with the mapping and fallback order in spec §A1/§A2.
2. In `ingestOTLPTraces`, set `SpanKind`, `StatusMessage` (field, then attribute),
   `TraceState`, `ScopeName`, and `ScopeVersion`. Build the `Events.*`/`Links.*` arrays per
   §A3. Format event timestamps yourself, because top-level timestamp normalization doesn't
   reach nested arrays.
3. In `ingestOTLPLogs`, set `ScopeName`/`ScopeVersion` from the scope object.
4. In the ERROR branch, prefer the first `exception` event's attributes (§A4). Keep the old
   fallback chain byte-for-byte.
5. Write the chdb round-trip test `TestOTLPIngestRoundTrip` **before** you settle the nested
   insert shape. Try dotted keys (`"Events.Name": [...]`) first. If the object form turns out
   to be silently dropped, also switch `/v1/ai` (`handlers_v1_ingest.go`, the
   `"Events": {...}` literal) to the shape that works.
6. Write the FakeDB unit tests listed in spec "A — tests". Include one test that feeds the
   captured `post__v1_traces__ingest` payload (copy it from `go/testdata/manifest.json`). It
   must assert that the row map is identical to the old code's output on every pre-existing
   key, and that the only new keys are the empty `Events.*`/`Links.*` arrays.
7. From `go/`, run `go vet ./... && go test ./...`. With libchdb, run
   `go test -tags chdb -count=1 -run TestOTLPIngestRoundTrip ./cmd/sobs/` and
   `go test -tags chdb -run TestGoldenCorpus ./goldenreplay/...`. Then run the coverage gate
   from `CONTRIBUTING.md`.

**Manual check (optional, with a running server):** send one span with `"kind": 2` and an
`exception` event to `POST /v1/traces` (JSON). On `/query`, run `SELECT SpanKind, Events.Name
FROM otel_traces ORDER BY Timestamp DESC LIMIT 1`. Then check `/logs` for the exception row
with the event's type.

**Done when:** spec acceptance items 1, 2 and 6 hold. The PR description states which nested
insert shape worked, whether `/v1/ai` changed, the test commands with their results, and
"golden: no re-capture needed" (or the changed routes with reasons).

---

## Prompt B — metric fidelity (M1, M2, M3 helper)

You are implementing **PR B** of `docs/observability-specs/specs/02_otlp_ingest_fidelity.md` in the
SOBS repo (Go server in `go/cmd/sobs`, embedded chDB). Read the spec's "constraint" section
and "PR B" section first. They are the source of truth.

**Goal:** exponential histograms and summaries are stored as real data instead of value-0
gauges. Metric rows carry resource and scope attributes in `Attributes`, while
`AttrFingerprint` stays unchanged. A tested `counterRateSQL` helper computes correct
per-instance counter rates.

**Hard constraints:**
- **Golden corpus.** `go/goldenreplay` byte-diffs every captured route against
  `go/testdata/golden.tar.gz`. The spec predicts **no** captured byte changes. If replay
  disagrees, change the code to keep the old bytes. Re-capture only if the diff is the point
  of the change, and list every changed route in the PR. Never hand-edit `golden.tar.gz`.
  Don't touch `templates/base.html`.
- **No DDL.** `ensureSchema` (`go/cmd/sobs/schema.go`) is a no-op on existing stores and on the
  golden fixture. Exponential histograms go in the existing `otel_metrics_histogram`.
  Summaries go in the existing gauge/sum tables. Resource attributes go in the existing
  `Attributes` map. Add nothing to `schema.sql`.
- `AttrFingerprint` must stay `attrFingerprint(dpAttrs)`, data-point attributes only.
  Existing anomaly rules and charts key on it.
- `service.name` must **not** be merged into `Attributes`. Leaving it out keeps the captured
  gauge ingest byte-identical.
- `counterRateSQL` takes every user value as a `?` arg, including the group-by attribute key
  (`Attributes[?]`). Never interpolate user input into the SQL string.
- **Coverage floor** `go/COVERAGE_FLOOR` (85.0 %). New code needs tests in the same PR.
- **No new dependencies.** Stdlib `math` is fine. No refactors beyond the functions named.
- Locate code by **function name**: `ingestOTLPMetrics` and its `base` closure,
  `otlpScopeAttrs`, `attrFingerprint`, `otlpIntList`, `formatPyNumber`
  (`go/cmd/sobs/otlp_ingest.go` and neighbours), and `storetest.FakeDB.Inserts`.
- **chdb tests only run in CI if listed.** Extend the `Dockerfile.ci` `-tags chdb ./cmd/sobs/`
  line's `-run` regex (added by spec 00 or PR A), or add the line.
- **No local libchdb?** Use the local-only `Dockerfile.capture` image or CI, as in
  `go/CHDB_PIN.md`. If you can't run the chdb steps, open the PR as a draft and say which
  commands didn't run.

**Steps:**
1. M2 (§B1): in the `base` closure, set `Attributes = stringify(merge(resource − service.name,
   scope attrs, dp attrs))`. Leave the fingerprint alone.
2. M1 (§B2): add an `exponentialHistogram` branch that writes `otel_metrics_histogram` rows
   via `expHistToExplicit`. Unit-test its invariants: `len(counts) == len(bounds)+1`, counts
   sum to `count`, bounds strictly increasing, scales −1/0/3, and the no-positive-buckets case.
3. M1 (§B3): add a `summary` branch. Write one gauge row per quantile, with a `quantile`
   attribute in both the map and the fingerprint. Add `<name>_sum`/`<name>_count` sum rows
   with `IsMonotonic=1` and temporality 2.
4. M1 (§B4): unknown metric types write nothing. Delete the value-0 fallback.
5. M3 (§B5): create `go/cmd/sobs/metrics_query.go` with `rateQuery` and
   `counterRateSQL(q rateQuery)`: explicit `From`/`To` and `StepS`, not a minutes-ending-now
   window, because spec 04's metrics explorer reuses it with its own window and step. Start
   from the spec's SQL sketch, which has **not** been executed. Check each construct the spec
   flags on chDB, and adapt any that are rejected.
6. Write the tests in spec "PR B — tests". The FakeDB unit tests must include the captured
   `post__v1_metrics__ingest` payload producing exactly the old row map. Add the chdb test
   `TestCounterRateSQL` with the four numeric vectors, plus an exp-histogram/summary round-trip.
   Add both chdb tests to the `Dockerfile.ci` line.
7. If spec 01 phase B (`metric` condition type with `rate`) has already landed, switch its
   `rate` SQL to `counterRateSQL` in this PR. Extend its test with vector 1 (two pods →
   2.0/s). If it hasn't landed, there's nothing to do: spec 01 already points at this helper.
8. From `go/`, run `go vet ./... && go test ./...`, then the chdb tests, `TestGoldenCorpus`, and
   the coverage gate.

**Manual check (optional):** use the k8s collector values in `k8s/otel-k8s-daemonset.yaml`
(`kubernetesAttributes` preset). Confirm that `/k8s` lists namespaces/nodes from the OTLP
(non-Prometheus) branch. That is the spec's "M2-k8s" expectation. Record the result in the PR,
whichever way it goes.

**Done when:** spec acceptance items 3, 4, 5 and 6 hold. The PR description lists which SQL
constructs needed adapting on chDB, the test commands with their results, and the golden
outcome.
