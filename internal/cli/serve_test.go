package cli

import "testing"

func TestDefaultListen(t *testing.T) {
	cases := map[string]string{
		"linux":  "172.20.0.1:8090",
		"darwin": "127.0.0.1:8090",
	}
	for goos, want := range cases {
		if got := defaultListen(goos); got != want {
			t.Errorf("defaultListen(%q) = %q, want %q", goos, got, want)
		}
	}
}
