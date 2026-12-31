package viewer

import "testing"

func TestStripMarkdownMarkers(t *testing.T) {
	t.Parallel()
	h := &handlers{}
	for _, tc := range []struct{ input, want string }{
		{"", ""},
		{"***___`", ""},
		{"é **日本語**\t _texte_", "é 日本語 texte"},
		{"a___b __c___d", "a_b c_d"},
		{"**bold** and _italic_ text", "bold and italic text"},
		{"a _*word*_ b", "a word b"},
		{"a _ _ b", "a b"},
		{"a_**_b", "ab"},
		{"snake_case and `code`", "snake_case and code"},
		{"  __bold__  text  ", "bold text"},
	} {
		if got := h.stripMarkdownMarkers(tc.input); got != tc.want {
			t.Errorf("stripMarkdownMarkers(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func BenchmarkStripMarkdownMarkers(b *testing.B) {
	h := &handlers{}
	b.ReportAllocs()
	for b.Loop() {
		h.stripMarkdownMarkers("**bold** __title__ `code` *word* _italic_ snake_case")
	}
}
