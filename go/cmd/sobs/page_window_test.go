package main

import (
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
	"time"
)

func utc(t *testing.T, s string) time.Time {
	t.Helper()
	v, ok := parseISOTimestamp(s)
	if !ok {
		t.Fatalf("bad test time %q", s)
	}
	return v.UTC()
}

func TestPageWindow(t *testing.T) {
	const (
		now      = "2026-11-29T15:10:30Z"
		badValue = "Invalid time value. Use ISO-8601, e.g. 2026-03-29T12:00:00Z"
		inverted = "Invalid time window: to_ts must be later than from_ts"
		tooLong  = "Invalid time window: the maximum length is 7 days"
	)
	for _, c := range []struct {
		name, fromTS, toTS, rng string
		from, to                string
		step                    int
		errMsg                  string
	}{
		{name: "default 1h", from: "2026-11-29T14:10:30Z", to: now, step: 60},
		{name: "unknown range", rng: "2y", from: "2026-11-29T14:10:30Z", to: now, step: 60},
		{name: "15m", rng: "15m", from: "2026-11-29T14:55:30Z", to: now, step: 60},
		{name: "4h", rng: "4h", from: "2026-11-29T11:10:30Z", to: now, step: 300},
		{name: "24h", rng: "24h", from: "2026-11-28T15:10:30Z", to: now, step: 900},
		{name: "7d", rng: "7d", from: "2026-11-22T15:10:30Z", to: now, step: 3600},
		{name: "180 buckets exactly", fromTS: "2026-11-29T12:10:30Z", from: "2026-11-29T12:10:30Z", to: now, step: 60},
		{name: "explicit wins over range", fromTS: "2026-11-01T10:00:07Z", toTS: "2026-11-01T11:00:09+00:00", rng: "7d",
			from: "2026-11-01T10:00:07Z", to: "2026-11-01T11:00:09Z", step: 60},
		{name: "offset converted to UTC", fromTS: "2026-11-29T15:00:00+01:00", from: "2026-11-29T14:00:00Z", to: now, step: 60},
		{name: "only to_ts", toTS: "2026-11-01T11:00:00Z", rng: "15m", from: "2026-11-01T10:45:00Z", to: "2026-11-01T11:00:00Z", step: 60},
		{name: "bad from_ts", fromTS: "yesterday", errMsg: badValue},
		{name: "bad to_ts", toTS: "later", errMsg: badValue},
		{name: "inverted", fromTS: "2026-11-29T12:00:00Z", toTS: "2026-11-29T11:00:00Z", errMsg: inverted},
		{name: "empty", fromTS: now, errMsg: inverted},
		{name: "over 7 days", fromTS: "2026-11-22T15:10:29Z", errMsg: tooLong},
	} {
		from, to, step, errMsg := pageWindow(utc(t, now), c.fromTS, c.toTS, c.rng)
		var wantFrom, wantTo time.Time
		if c.errMsg == "" {
			wantFrom, wantTo = utc(t, c.from), utc(t, c.to)
		}
		if !from.Equal(wantFrom) || !to.Equal(wantTo) || step != c.step || errMsg != c.errMsg {
			t.Errorf("%s: got %v %v %d %q, want %v %v %d %q", c.name, from, to, step, errMsg, wantFrom, wantTo, c.step, c.errMsg)
		}
	}
}

func TestSeriesBoundsAndBucketAxis(t *testing.T) {
	for _, c := range []struct {
		name, from, to, sFrom, sTo string
		step, buckets              int
	}{
		{"floors both", "2026-11-29T14:02:31Z", "2026-11-29T15:12:00.5Z", "2026-11-29T14:00:00Z", "2026-11-29T15:10:00Z", 300, 14},
		{"aligned unchanged", "2026-11-29T14:00:00Z", "2026-11-29T15:00:00Z", "2026-11-29T14:00:00Z", "2026-11-29T15:00:00Z", 900, 4},
		{"empty after floor", "2026-11-29T14:01:00Z", "2026-11-29T14:04:00Z", "2026-11-29T14:00:00Z", "2026-11-29T14:05:00Z", 300, 1},
		{"daily step is UTC midnight", "2026-11-27T14:01:00Z", "2026-11-29T14:04:00Z", "2026-11-27T00:00:00Z", "2026-11-29T00:00:00Z", 86400, 2},
	} {
		sFrom, sTo := seriesBounds(utc(t, c.from), utc(t, c.to), c.step)
		if !sFrom.Equal(utc(t, c.sFrom)) || !sTo.Equal(utc(t, c.sTo)) {
			t.Errorf("%s: bounds %v %v", c.name, sFrom, sTo)
		}
		axis := bucketAxis(sFrom, sTo, c.step)
		if len(axis) != c.buckets || axis[0] != sFrom.Unix() || axis[len(axis)-1] != sTo.Unix()-int64(c.step) {
			t.Errorf("%s: axis %v", c.name, axis)
		}
	}
	at := utc(t, "2026-11-29T14:00:00Z")
	if axis := bucketAxis(at, at, 60); axis != nil {
		t.Errorf("empty window: %v", axis)
	}
	if axis := bucketAxis(at, at.Add(time.Hour), 0); axis != nil {
		t.Errorf("zero step: %v", axis)
	}
}

func TestWindowLinks(t *testing.T) {
	r := httptest.NewRequest("GET", "/logs/explore?q=a+%26b&cols=x&cols=y&offset=50&range=24h", nil)
	links := windowLinks(r, "24h")
	var labels, active []string
	for i, l := range links {
		labels = append(labels, l.Label)
		if l.Active {
			active = append(active, l.Label)
		}
		if l.URL[0] != '?' {
			t.Fatalf("URL %q is not query-only", l.URL)
		}
		q, err := url.ParseQuery(l.URL[1:])
		if err != nil {
			t.Fatal(err)
		}
		want := url.Values{"q": {"a &b"}, "cols": {"x", "y"}, "range": {[]string{"15m", "1h", "4h", "24h", "7d"}[i]}}
		if !reflect.DeepEqual(q, want) {
			t.Errorf("query = %v, want %v", q, want)
		}
	}
	if want := []string{"Past 15 minutes", "Past 1 hour", "Past 4 hours", "Past 24 hours", "Past 7 days"}; !reflect.DeepEqual(labels, want) {
		t.Errorf("labels = %v", labels)
	}
	if !reflect.DeepEqual(active, []string{"Past 24 hours"}) {
		t.Errorf("active = %v", active)
	}
	if r.URL.Query().Get("offset") != "50" {
		t.Error("request URL was modified")
	}

	// No or unknown range: the default is the active one, matching pageWindow.
	for _, current := range []string{"", "bogus"} {
		for _, l := range windowLinks(httptest.NewRequest("GET", "/x", nil), current) {
			if l.Active != (l.Label == "Past 1 hour") {
				t.Errorf("current %q: %s active = %v", current, l.Label, l.Active)
			}
		}
	}

	// A custom window has no active link and loses its bounds.
	for _, query := range []string{"from_ts=2026-11-29T14:00:00Z", "to_ts=2026-11-29T15:00:00Z"} {
		for _, l := range windowLinks(httptest.NewRequest("GET", "/x?"+query, nil), "1h") {
			if l.Active {
				t.Errorf("%s: %s is active", query, l.Label)
			}
			if q, _ := url.ParseQuery(l.URL[1:]); q.Has("from_ts") || q.Has("to_ts") {
				t.Errorf("%s: bounds kept in %s", query, l.URL)
			}
		}
	}
}

func TestWindowLabel(t *testing.T) {
	from, to := utc(t, "2026-11-29T14:00:00Z"), utc(t, "2026-11-29T15:10:00Z")
	for _, c := range []struct {
		key      string
		from, to time.Time
		custom   bool
		want     string
	}{
		{"15m", from, to, false, "Past 15 minutes"},
		{"7d", from, to, false, "Past 7 days"},
		{"", from, to, false, "Past 1 hour"},
		{"1h", from, to, true, "Nov 29 14:00 – 15:10 UTC"},
		{"", from.In(time.FixedZone("x", 11*3600)), to, true, "Nov 29 14:00 – 15:10 UTC"},
		{"", utc(t, "2026-11-28T23:00:00Z"), to, true, "Nov 28 23:00 – Nov 29 15:10 UTC"},
	} {
		if got := windowLabel(c.key, c.from, c.to, c.custom); got != c.want {
			t.Errorf("windowLabel(%q, custom=%v) = %q, want %q", c.key, c.custom, got, c.want)
		}
	}
}
