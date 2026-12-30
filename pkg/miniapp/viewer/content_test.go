package viewer

import "testing"

func TestStripMarkdownMarkers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ input, want string }{
		{"**bold** and _italic_ text", "bold and italic text"},
		{"a _*word*_ b", "a word b"},
		{"a _ _ b", "a b"},
		{"a_**_b", "ab"},
		{"snake_case and `code`", "snake_case and code"},
		{"  __bold__  text  ", "bold text"},
	} {
		if got := stripMarkdownMarkers(tc.input); got != tc.want {
			t.Errorf("stripMarkdownMarkers(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}
