package validate

import (
	"strings"
	"testing"

	"github.com/greyeye/tallyman/internal/diff"
)

func TestMarkdownCellsCannotBreakOut(t *testing.T) {
	r := &Response{
		Result:  "review",
		Reasons: []string{"x <script>alert(1)</script>"},
		Diff: []diff.Change{{
			Object: "ConfigMap/ns/c",
			Path:   "data.cmd",
			Old:    "a | b",
			New:    "line1\nline2 `tick` ``two``",
		}},
		Base: strings.Repeat("a", 40), Candidate: strings.Repeat("b", 40),
	}
	md := markdown(r)
	for _, line := range strings.Split(md, "\n") {
		if strings.HasPrefix(line, "| `ConfigMap") && strings.Count(strings.ReplaceAll(line, `\|`, ""), "|") != 5 {
			t.Fatalf("row has extra cells: %s", line)
		}
	}
	if strings.Contains(md, "<script>") {
		t.Fatalf("html not escaped:\n%s", md)
	}
	if !strings.Contains(md, "```") {
		t.Fatalf("value with backticks needs a longer fence:\n%s", md)
	}
}

func TestMarkdownPass(t *testing.T) {
	md := markdown(&Response{Result: "pass", Ignored: []diff.Change{{Object: "Deployment/ns/d", Path: "spec.x", Old: "1", New: "2", Rule: "spec.x"}}})
	if !strings.Contains(md, "Tallyman: pass") || !strings.Contains(md, "1 expected change(s)") {
		t.Fatalf("unexpected pass markdown:\n%s", md)
	}
}
