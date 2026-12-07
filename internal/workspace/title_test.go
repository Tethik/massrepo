package workspace

import (
	"bytes"
	"strings"
	"testing"
)

func TestTitleWriter(t *testing.T) {
	const prefix = "[ws] 1234"
	for _, tt := range []struct {
		name string
		in   string
		want string
	}{
		{name: "plain text", in: "hello\r\nworld", want: "hello\r\nworld"},
		{name: "osc 0 bel", in: "a\x1b]0;✳ Claude Code\ab", want: "a\x1b]0;[ws] 1234 : ✳ Claude Code\ab"},
		{name: "osc 2 st", in: "\x1b]2;vim\x1b\\", want: "\x1b]2;[ws] 1234 : vim\x1b\\"},
		{name: "empty title", in: "\x1b]0;\a", want: "\x1b]0;[ws] 1234\a"},
		{name: "already prefixed", in: "\x1b]0;[ws] 1234 : x\a", want: "\x1b]0;[ws] 1234 : x\a"},
		{name: "osc 1 untouched", in: "\x1b]1;icon\a", want: "\x1b]1;icon\a"},
		{
			name: "osc 8 hyperlink untouched",
			in:   "\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\",
			want: "\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\",
		},
		{name: "csi untouched", in: "\x1b[31mred\x1b[0m", want: "\x1b[31mred\x1b[0m"},
		{name: "double esc", in: "\x1b\x1b[0m", want: "\x1b\x1b[0m"},
		{name: "esc inside osc aborts", in: "\x1b]0;ti\x1b[0m", want: "\x1b]0;ti\x1b[0m"},
		{
			name: "oversized osc flushed",
			in:   "\x1b]0;" + strings.Repeat("x", maxOSCLen) + "\a",
			want: "\x1b]0;" + strings.Repeat("x", maxOSCLen) + "\a",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var whole bytes.Buffer
			if _, err := newTitleWriter(&whole, prefix).Write([]byte(tt.in)); err != nil {
				t.Fatal(err)
			}
			if got := whole.String(); got != tt.want {
				t.Errorf("titleWriter(%q) = %q, want %q", tt.in, got, tt.want)
			}

			var split bytes.Buffer
			w := newTitleWriter(&split, prefix)
			for i := range len(tt.in) {
				if _, err := w.Write([]byte{tt.in[i]}); err != nil {
					t.Fatal(err)
				}
			}
			if got := split.String(); got != tt.want {
				t.Errorf("titleWriter(%q) byte-by-byte = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestSessionTitle(t *testing.T) {
	if got, want := sessionTitle("my-ws", "abc"), "[my-ws] abc"; got != want {
		t.Errorf("sessionTitle(my-ws, abc) = %q, want %q", got, want)
	}
}
