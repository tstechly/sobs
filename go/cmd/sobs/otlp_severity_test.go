package main

import "testing"

func TestOtlpSeverity(t *testing.T) {
	cases := []struct {
		text   string
		num    any
		level  string
		number int
	}{
		// number only: OTel ranges
		{"", float64(1), "TRACE", 1}, {"", float64(4), "TRACE", 4},
		{"", float64(5), "DEBUG", 5}, {"", float64(8), "DEBUG", 8},
		{"", float64(9), "INFO", 9}, {"", float64(12), "INFO", 12},
		{"", float64(13), "WARN", 13}, {"", float64(16), "WARN", 16},
		{"", float64(17), "ERROR", 17}, {"", float64(20), "ERROR", 20},
		{"", float64(21), "FATAL", 21}, {"", float64(24), "FATAL", 24},
		// text only
		{"warn", nil, "WARN", 13}, {"Error", float64(0), "ERROR", 17},
		// both: keep the given number
		{"warn", float64(14), "WARN", 14}, {"notice", float64(10), "NOTICE", 10},
		// neither, or number outside 1-24
		{"", nil, "INFO", 9}, {"", float64(25), "INFO", 9}, {"error", float64(-1), "ERROR", 17},
	}
	for _, c := range cases {
		level, number := otlpSeverity(map[string]any{"severityText": c.text, "severityNumber": c.num})
		if level != c.level || number != c.number {
			t.Errorf("otlpSeverity(%q, %v) = %q, %d; want %q, %d", c.text, c.num, level, number, c.level, c.number)
		}
	}
}
