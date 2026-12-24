package render

import "testing"

// TestEscapeHTMLMatchesMarkupSafe pins escapeHTML to MarkupSafe's escape() output: exactly
// the five characters & < > " ' are replaced, with numeric entities for the quotes.
func TestEscapeHTMLMatchesMarkupSafe(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"empty", "", ""},
		{"plain", "hello world", "hello world"},
		{"ampersand", "a & b", "a &amp; b"},
		{"angle brackets", "<script>", "&lt;script&gt;"},
		{"double quote", `say "hi"`, "say &#34;hi&#34;"},
		{"single quote", "it's", "it&#39;s"},
		{"already escaped", "&amp;", "&amp;amp;"},
		{"unicode untouched", "zażółć → ✓", "zażółć → ✓"},
		{"other punctuation untouched", "/=`{}()", "/=`{}()"},
		{"attribute injection", `" onerror='x'`, "&#34; onerror=&#39;x&#39;"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := escapeHTML(tc.in); got != tc.want {
				t.Errorf("escapeHTML(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
