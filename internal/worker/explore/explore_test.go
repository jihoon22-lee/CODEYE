package explore

import "testing"

func TestGlobRegexp(t *testing.T) {
	for _, c := range []struct {
		glob string
		yes  []string
		no   []string
	}{
		{"*.go", []string{"a.go", "x/y/a.go"}, []string{"a.go.txt", "a.md"}},
		{"internal/*.go", []string{"internal/a.go"}, []string{"internal/x/a.go", "a/internal/a.go"}},
		{"internal/**/*.go", []string{"internal/a.go", "internal/x/y/a.go"}, []string{"cmd/a.go"}},
		{"**/test_?.py", []string{"test_a.py", "x/test_b.py"}, []string{"x/test_ab.py"}},
		{"*.{ts,tsx}", []string{"a/b.ts", "b.tsx"}, []string{"b.js"}},
		{"a+b(c).go", []string{"a+b(c).go"}, []string{"aab(c).go"}},
	} {
		re, err := Glob(c.glob)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range c.yes {
			if !re.MatchString(p) {
				t.Fatalf("%s did not match %s", c.glob, p)
			}
		}
		for _, p := range c.no {
			if re.MatchString(p) {
				t.Fatalf("%s matched %s", c.glob, p)
			}
		}
	}
	if _, err := Glob("{a,b"); err == nil {
		t.Fatal("unclosed brace accepted")
	}
}
