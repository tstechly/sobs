package main

// apm_sql.go holds SQL fragments shared by the APM pages (spec 03 §3.1).

// entrySpanPredicate selects spans that represent a request entering a service.
// ponytail: before T18 (spec 02 PR A) SpanKind is almost always INTERNAL, so root spans carry
// the weight. Root CLIENT spans are excluded: /v1/ai and the AI helper write parentless CLIENT
// spans that are outbound calls, not requests.
const entrySpanPredicate = "(SpanKind IN ('SERVER','CONSUMER') OR (ParentSpanId = '' AND SpanKind != 'CLIENT'))"
