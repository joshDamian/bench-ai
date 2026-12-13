package bench

import "testing"

// Numbers in the tools' prose read as a person writes them: a pid of 3380504 is not 3.380504e+06.
func TestToolTextPrintsWholeNumbersAsDigits(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{float64(3380504), "3380504"},
		{float64(1175290), "1175290"},
		{float64(165), "165"},
		{float64(0), "0"},
		{float64(-42), "-42"},
		{1.5, "1.5"},
		{"vault", "vault"},
		{nil, "<nil>"},
	}
	for _, c := range cases {
		if got := plainNum(c.in); got != c.want {
			t.Errorf("plainNum(%v) = %q, want %q", c.in, got, c.want)
		}
	}
	f := O("age_seconds", float64(1175290), "file", "trading/logs/meme-stream.log")
	if got := factsLine(f); got != "age_seconds=1175290 file=trading/logs/meme-stream.log" {
		t.Errorf("factsLine = %q", got)
	}
}
