package cmd

import (
	"strings"
	"testing"
)

func TestSubstitutePositionalDoesNotSplitMultiDigitPlaceholders(t *testing.T) {
	positional := []string{"one", "two", "3", "4", "5", "6", "7", "8", "9", "ten"}
	got := substitutePositional(`a="$1" b="$10" c="$11"`, positional)
	want := `a="one" b="ten" c="$11"`
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestSubstitutedValuesAreNotSubstitutedAgain(t *testing.T) {
	got := substitutePositional(`x="$1" y="$2"`, []string{"$2", "second"})
	want := `x="\$2" y="second"`
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestSplitScriptArgs(t *testing.T) {
	named, positional := splitScriptArgs([]string{"code=abc=d", "plain", "x="})
	if named["code"] != "abc=d" {
		t.Fatalf("named = %v", named)
	}
	if _, ok := named["x"]; !ok {
		t.Fatalf("empty value lost: %v", named)
	}
	if len(positional) != 1 || positional[0] != "plain" {
		t.Fatalf("positional = %v", positional)
	}
}

func TestRenderScriptOnlyAddsTheHeaderToGroovy(t *testing.T) {
	groovy, err := renderScript("groovy", "println params.x", map[string]string{"x": "1"}, nil)
	if err != nil || !strings.Contains(groovy, "binding.setVariable('params', params)") ||
		!strings.HasSuffix(groovy, "println params.x") {
		t.Fatalf("groovy: %v\n%s", err, groovy)
	}
	js, err := renderScript("javascript", "print('a')", nil, []string{"a"})
	if err != nil || js != "print('a')" {
		t.Fatalf("javascript must be sent unchanged: %v %q", err, js)
	}
	if _, err := renderScript("beanshell", "x", map[string]string{"k": "v"}, nil); err == nil {
		t.Fatal("named params on beanshell must be refused")
	}
}
