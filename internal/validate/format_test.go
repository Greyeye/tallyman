package validate

import (
	"testing"

	formatcfg "github.com/go-git/go-git/v6/plumbing/format/config"
)

// The SHA-256 runs must really be SHA-256: a 64-character base, from a mirror
// whose format was detected from the remote.
func TestFormatIsDetected(t *testing.T) {
	eachFormat(t, func(t *testing.T, of formatcfg.ObjectFormat) {
		o, base := setup(t, of)
		o.branch("candidate/app/f", base)
		sha := o.commit("bump", map[string]string{"apps/app.yaml": manifest("app-1.0.1", "ghcr.io/x/app:1.0.1", 80)})
		o.checkout("main")
		want := 40
		if of == formatcfg.SHA256 {
			want = 64
		}
		r := run(t, service(t, o), sha)
		if len(r.Base) != want || len(r.Candidate) != want {
			t.Fatalf("%s: base %q candidate %q, want %d chars", of, r.Base, r.Candidate, want)
		}
	})
}
