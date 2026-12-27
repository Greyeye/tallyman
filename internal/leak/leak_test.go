package leak

import (
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	sc, err := New()
	if err != nil {
		t.Fatal(err)
	}
	const key = "AKIAZ7XQ3MBN5TWC2ERP" // betterleaks:allow
	cases := []struct {
		name, in string
		found    bool
	}{
		{"aws key", `env: [{"name":"AWS_KEY","value":"` + key + `"}]`, true},
		{"plain config", `spec.replicas: 3`, false},
		{"image tag", `image: ghcr.io/x/app:1.2.3`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, found := sc.Redact(c.in)
			if found != c.found {
				t.Fatalf("found = %v, want %v (out %q)", found, c.found, out)
			}
			if strings.Contains(out, key) {
				t.Fatalf("key left in output: %q", out)
			}
			if c.found && !strings.Contains(out, Redacted) {
				t.Fatalf("want %s in %q", Redacted, out)
			}
			if !c.found && out != c.in {
				t.Fatalf("clean input changed: %q", out)
			}
		})
	}
}
