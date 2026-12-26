package validate

import (
	"fmt"
	"strings"

	"github.com/greyeye/tallyman/internal/diff"
)

// maxRows caps each table, keeping the text well under GitHub's 65536
// character limit for a PR description.
const maxRows = 50

// markdown renders a response for people: what needs a look first, then what
// matched an ignore rule, then the Secrets that were never compared.
func markdown(r *Response) string {
	var b strings.Builder
	if r.Result == "pass" {
		b.WriteString("### ✅ Tallyman: pass\n\nEvery change matched an ignore rule.\n")
	} else {
		b.WriteString("### ⚠️ Tallyman: review needed\n\n")
		for _, reason := range r.Reasons {
			fmt.Fprintf(&b, "- %s\n", text(reason))
		}
	}

	if len(r.Added)+len(r.Removed) > 0 {
		b.WriteString("\n#### Objects added or removed\n\n")
		for _, id := range r.Added {
			fmt.Fprintf(&b, "- **added** %s\n", code(id))
		}
		for _, id := range r.Removed {
			fmt.Fprintf(&b, "- **removed** %s\n", code(id))
		}
	}

	if len(r.Diff) > 0 {
		b.WriteString("\n#### Unexpected changes\n\nThese match no ignore rule.\n\n")
		table(&b, r.Diff, false)
	}

	if len(r.Ignored) > 0 {
		fmt.Fprintf(&b, "\n<details><summary>%d expected change(s), each matched an ignore rule</summary>\n\n", len(r.Ignored))
		table(&b, r.Ignored, true)
		b.WriteString("\n</details>\n")
	}

	if len(r.Excluded) > 0 {
		fmt.Fprintf(&b, "\n<details><summary>%d Secret(s), not compared</summary>\n\n", len(r.Excluded))
		for _, id := range r.Excluded {
			fmt.Fprintf(&b, "- %s\n", code(id))
		}
		b.WriteString("\n</details>\n")
	}

	fmt.Fprintf(&b, "\nCompared %s (main) with %s (candidate).\n", code(short(r.Base)), code(short(r.Candidate)))
	return b.String()
}

func table(b *strings.Builder, changes []diff.Change, withRule bool) {
	if withRule {
		b.WriteString("| Object | Path | Old | New | Rule |\n|---|---|---|---|---|\n")
	} else {
		b.WriteString("| Object | Path | Old | New |\n|---|---|---|---|\n")
	}
	for i, ch := range changes {
		if i == maxRows {
			fmt.Fprintf(b, "\n…and %d more.\n", len(changes)-i)
			return
		}
		fmt.Fprintf(b, "| %s | %s | %s | %s |", code(ch.Object), code(ch.Path),
			code(diff.FormatValue(ch.Old)), code(diff.FormatValue(ch.New)))
		if withRule {
			fmt.Fprintf(b, " %s |", code(ch.Rule))
		}
		b.WriteString("\n")
	}
}

// code puts s in an inline code span that a table cell cannot break out of:
// no pipes, no newlines, and a fence longer than any backtick run inside.
func code(s string) string {
	s = strings.NewReplacer("|", `\|`, "\r", " ", "\n", " ").Replace(s)
	fence := "`"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		s = " " + s + " "
	}
	return fence + s + fence
}

// text makes free text safe to put on a list line: no HTML, no line breaks.
func text(s string) string {
	return strings.NewReplacer("<", "&lt;", ">", "&gt;", "\r", " ", "\n", " ").Replace(s)
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
