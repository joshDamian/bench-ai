package worker

import (
	"context"
	"strings"
	"testing"
)

// A tunnel reaches only this machine: localhost and an unspecified address mean loopback, and
// an IP that belongs to another machine is refused even when it is a part's listen address.
func TestATunnelDialsOnlyThisMachine(t *testing.T) {
	ctx := context.Background()
	for listen, want := range map[string]string{
		"localhost:8080": "127.0.0.1:8080",
		"127.0.0.1:8080": "127.0.0.1:8080",
		"0.0.0.0:8080":   "127.0.0.1:8080",
		"[::]:8080":      "[::1]:8080",
	} {
		got, err := localDialAddress(ctx, listen)
		if err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", listen, got, err, want)
		}
	}
	for _, listen := range []string{"203.0.113.9:80", "example.com:80", "127.0.0.1"} {
		if got, err := localDialAddress(ctx, listen); err == nil {
			t.Errorf("%s was allowed as %s", listen, got)
		}
	}
	if _, err := localDialAddress(ctx, "203.0.113.9:80"); err == nil || !strings.Contains(err.Error(), "not an address on this worker") {
		t.Errorf("the refusal does not say why: %v", err)
	}
}
