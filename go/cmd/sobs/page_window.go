package main

import (
	"net/http"
	"strings"
	"time"
)

// page_window.go is the shared time window of the explorer pages (spec 03 §3.5, spec 11 §2.5).
// The window stays per handler: nothing here is read by baseContext.

// maxPageWindow caps the window length, not its age.
// ponytail: fixed cap; make it a setting only if someone asks.
const maxPageWindow = 7 * 24 * time.Hour

const defaultPageRange = "1h"

// pageRanges lists the allowed `range` values in menu order.
var pageRanges = []struct {
	key, label string
	d          time.Duration
}{
	{"15m", "Past 15 minutes", 15 * time.Minute},
	{"1h", "Past 1 hour", time.Hour},
	{"4h", "Past 4 hours", 4 * time.Hour},
	{"24h", "Past 24 hours", 24 * time.Hour},
	{"7d", "Past 7 days", maxPageWindow},
}

// pageRange resolves a `range` value; an empty or unknown one means the default.
func pageRange(key string) (string, string, time.Duration) {
	for _, r := range pageRanges {
		if r.key == key {
			return r.key, r.label, r.d
		}
	}
	return pageRange(defaultPageRange)
}

// pageWindow returns the exact [from, to) window and the timeseries bucket step. A missing
// bound is derived from the other one: to = now, from = to - range. On error only errMsg is set.
func pageWindow(now time.Time, fromTS, toTS, rangeParam string) (from, to time.Time, stepS int, errMsg string) {
	const badValue = "Invalid time value. Use ISO-8601, e.g. 2026-03-29T12:00:00Z"
	_, _, length := pageRange(rangeParam)

	to = now.UTC()
	if raw := strings.TrimSpace(toTS); raw != "" {
		t, ok := parseISOTimestamp(raw)
		if !ok {
			return time.Time{}, time.Time{}, 0, badValue
		}
		to = t.UTC()
	}
	from = to.Add(-length)
	if raw := strings.TrimSpace(fromTS); raw != "" {
		t, ok := parseISOTimestamp(raw)
		if !ok {
			return time.Time{}, time.Time{}, 0, badValue
		}
		from = t.UTC()
	}
	if !to.After(from) {
		return time.Time{}, time.Time{}, 0, "Invalid time window: to_ts must be later than from_ts"
	}
	if to.Sub(from) > maxPageWindow {
		return time.Time{}, time.Time{}, 0, "Invalid time window: the maximum length is 7 days"
	}
	// The smallest step giving at most 180 buckets; the last one covers any window up to the cap.
	for _, stepS = range []int{60, 300, 900, 3600, 10800, 21600, 43200, 86400} {
		if to.Sub(from) <= 180*time.Duration(stepS)*time.Second {
			break
		}
	}
	return from, to, stepS, ""
}

// seriesBounds floors from/to to the step so every bucket is full and the same bounds feed the
// SQL filter and the per-bucket rate. If both floor to one bucket start, that bucket is kept.
// stepS must be positive, as returned by a successful pageWindow.
func seriesBounds(from, to time.Time, stepS int) (sFrom, sTo time.Time) {
	step := time.Duration(stepS) * time.Second
	sFrom, sTo = from.UTC().Truncate(step), to.UTC().Truncate(step)
	if !sTo.After(sFrom) {
		sTo = sFrom.Add(step)
	}
	return sFrom, sTo
}

// bucketAxis lists the bucket starts (unix s) sFrom … sTo−step. A non-positive step (a failed
// pageWindow) gives no buckets.
func bucketAxis(sFrom, sTo time.Time, stepS int) []int64 {
	if stepS <= 0 {
		return nil
	}
	var axis []int64
	for s := sFrom.Unix(); s < sTo.Unix(); s += int64(stepS) {
		axis = append(axis, s)
	}
	return axis
}

// windowLink is one entry of the time pill menu.
type windowLink struct {
	Label, URL string
	Active     bool
}

// windowLinks returns one link per allowed range, built from r's URL with `range` set and
// from_ts/to_ts/offset removed. Active marks the current range (none when from_ts/to_ts win).
// The URLs are query-only, so they resolve against the current page under any base path.
func windowLinks(r *http.Request, current string) []windowLink {
	q := r.URL.Query()
	custom := strings.TrimSpace(q.Get("from_ts")) != "" || strings.TrimSpace(q.Get("to_ts")) != ""
	currentKey, _, _ := pageRange(current)
	q.Del("from_ts")
	q.Del("to_ts")
	q.Del("offset")
	links := make([]windowLink, 0, len(pageRanges))
	for _, pr := range pageRanges {
		q.Set("range", pr.key)
		links = append(links, windowLink{Label: pr.label, URL: "?" + q.Encode(), Active: !custom && pr.key == currentKey})
	}
	return links
}

// windowLinkItems converts links for the time_pill macro: the template engine renders a typed
// Go slice as one blank item and can't read struct fields.
func windowLinkItems(links []windowLink) []any {
	items := make([]any, 0, len(links))
	for _, l := range links {
		items = append(items, map[string]any{"label": l.Label, "url": l.URL, "active": l.Active})
	}
	return items
}

// windowLabel returns "Past 15 minutes" style text for a range, or
// "Nov 29 14:00 – 15:10 UTC" when the window came from from_ts/to_ts.
func windowLabel(rangeKey string, from, to time.Time, custom bool) string {
	if !custom {
		_, label, _ := pageRange(rangeKey)
		return label
	}
	from, to = from.UTC(), to.UTC()
	end := "15:04"
	if from.Format("2006-01-02") != to.Format("2006-01-02") {
		end = "Jan 2 15:04"
	}
	return from.Format("Jan 2 15:04") + " – " + to.Format(end) + " UTC"
}
