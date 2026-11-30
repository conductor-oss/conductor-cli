package testutil

import "testing"

func TestTerminalScreen(t *testing.T) {
	cases := []struct{ input, want string }{
		{"Resolve: demo\r\x1b[2Kdemo\r\n", "demo\n"},
		{"Resolve: demo\rresult", "resulte: demo"},
		{"\x1b[32mSUCCEEDED\x1b[0m\r\n", "SUCCEEDED\n"},
		{"old\r\nnext\x1b[1A\r\x1b[2Knew", "new\nnext"},
		{"abc\r\x1b[2C\x1b[Kx\bY", "abY"},
		{"abcdef\x1b[3G\x1b[1K\x1b[1DX", " X def"},
		{"first\r\x1b[2Bsecond", "first\n\nsecond"},
		{"first\r\nsecond\x1b[A\r\x1b[Jnew", "new"},
		{"first\r\nsecond\x1b[A\r\x1b[Linserted", "inserted\nfirst\nsecond"},
	}
	for _, c := range cases {
		if got := Screen(c.input); got != c.want {
			t.Errorf("screen(%q) = %q, want %q", c.input, got, c.want)
		}
	}
}
