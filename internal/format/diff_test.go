package format

import (
	"bytes"
	"strings"
	"testing"
)

func TestDiffExactPreviews(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		original  string
		formatted string
		filename  string
		want      string
	}{
		{
			name:      "identical content is empty",
			original:  "---\nname: test\n---\nContent.\n",
			formatted: "---\nname: test\n---\nContent.\n",
			filename:  "test.md",
			want:      "",
		},
		{
			name:      "inserted line keeps unchanged suffix",
			original:  "line1\nline2\n",
			formatted: "line1\ninserted\nline2\n",
			filename:  "report.md",
			want:      "--- report.md\n+++ report.md (formatted)\n+ inserted\n",
		},
		{
			name:      "deleted line keeps unchanged suffix",
			original:  "line1\nremoved\nline2\n",
			formatted: "line1\nline2\n",
			filename:  "report.md",
			want:      "--- report.md\n+++ report.md (formatted)\n- removed\n",
		},
		{
			name:      "replacement deletes before insert",
			original:  "old\n",
			formatted: "new\n",
			filename:  "swap.md",
			want:      "--- swap.md\n+++ swap.md (formatted)\n- old\n+ new\n",
		},
		{
			name:      "middle change does not cascade over suffix",
			original:  "1\n2\n3\n4\n5\n",
			formatted: "1\n2\nx\n4\n5\n",
			filename:  "chain.md",
			want:      "--- chain.md\n+++ chain.md (formatted)\n- 3\n+ x\n",
		},
		{
			name:      "repeated anchor takes earliest split tie",
			original:  "x\nm\n",
			formatted: "m\nx\n",
			filename:  "anchor.md",
			want:      "--- anchor.md\n+++ anchor.md (formatted)\n- x\n+ x\n",
		},
		{
			name:      "blank-line deletion stays visible",
			original:  "a\n\nb\n",
			formatted: "a\nb\n",
			filename:  "blank.md",
			want:      "--- blank.md\n+++ blank.md (formatted)\n- \n",
		},
		{
			name:      "blank-line insertion stays visible",
			original:  "a\nb\n",
			formatted: "a\n\nb\n",
			filename:  "blank.md",
			want:      "--- blank.md\n+++ blank.md (formatted)\n+ \n",
		},
		{
			name:      "terminal newline stays visible",
			original:  "a",
			formatted: "a\n",
			filename:  "newline.md",
			want:      "--- newline.md\n+++ newline.md (formatted)\n+ \n",
		},
		{
			name:      "carriage return stays in line content",
			original:  "a\r\n",
			formatted: "a\n",
			filename:  "cr.md",
			want:      "--- cr.md\n+++ cr.md (formatted)\n- a\r\n+ a\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := Diff(tt.original, tt.formatted, tt.filename); got != tt.want {
				t.Fatalf("Diff() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDiffAnchorsUnchangedRegions(t *testing.T) {
	t.Parallel()

	original := "keep head\nstale\nkeep middle\nkeep tail\n"
	formatted := "keep head\nkeep middle\nkeep tail\n"
	want := "--- body.md\n+++ body.md (formatted)\n- stale\n"

	if got := Diff(original, formatted, "body.md"); got != want {
		t.Fatalf("Diff() = %q, want %q", got, want)
	}
}

func TestDiffAlignmentLimit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		a, b int
		over bool
	}{
		{1, 3_999_999, false}, {1, 4_000_000, false}, {1, 4_000_001, true},
		{int(^uint(0) >> 1), 2, true}, {100, 0, false},
	} {
		if exceedsAlignmentLimit(tc.a, tc.b) != tc.over {
			t.Errorf("unexpected alignment choice for %d by %d", tc.a, tc.b)
		}
	}
	for _, n := range []int{1999, 2000, 2001} {
		old := strings.Split(strings.Repeat("a\n", 1999)+"a", "\n")
		next := strings.Split(strings.Repeat("b\n", n-1)+"b", "\n")
		old[1], next[1] = "anchor", "anchor"
		var buf bytes.Buffer
		writeLineEdits(&buf, old, next)
		want := "- a\n+ b\n" + strings.Repeat("- a\n", 1998) + strings.Repeat("+ b\n", n-2)
		if n > 2000 {
			want = "- a\n- anchor\n" + strings.Repeat("- a\n", 1998) + "+ b\n+ anchor\n" + strings.Repeat("+ b\n", n-2)
		}
		if buf.String() != want {
			t.Errorf("unexpected alignment for 2000 by %d", n)
		}
	}
}

func TestDiffMillionLines(t *testing.T) {
	const n = 1_000_000
	old, next := strings.Repeat("a\n", n), strings.Repeat("b\n", n)
	const header = "--- large.md\n+++ large.md (formatted)\n"
	got := Diff(old, next, "large.md")
	if len(got) != len(header)+8*n || !strings.HasPrefix(got, header) || strings.Count(got[len(header):len(header)+4*n], "- a\n") != n || strings.Count(got[len(header)+4*n:], "+ b\n") != n {
		t.Fatal("large replacement must emit all deletions before insertions")
	}
	got = Diff("a\nanchor\nx\n"+old, "b\nanchor\ny\n"+old, "large.md")
	if got != header+"- a\n+ b\n- x\n+ y\n" {
		t.Fatal("long suffix should be trimmed before alignment")
	}
}

func BenchmarkDiffAlignmentLimit(b *testing.B) {
	old := strings.Split(strings.Repeat("a\n", 1999)+"a", "\n")
	next := strings.Split(strings.Repeat("b\n", 2000)+"b", "\n")
	for _, tc := range []struct {
		name   string
		render func(*bytes.Buffer, []string, []string)
		pairs  int
	}{
		{"hirschberg", alignEdits, len(old) * len(next)},
		{"bounded", writeLineEdits, 0},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var buf bytes.Buffer
				tc.render(&buf, old, next)
			}
			b.ReportMetric(float64(tc.pairs), "initial-LCS-pairs/op")
		})
	}
}
