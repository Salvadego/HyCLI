package cmd

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Salvadego/hac/hac"
)

func TestDiffPropertiesReportsChangedAndOneSidedKeys(t *testing.T) {
	a := map[string]string{"same": "1", "changed": "a", "only.a": "x"}
	b := map[string]string{"same": "1", "changed": "b", "only.b": "y"}

	got := diffProperties(a, b)
	keys := make([]string, 0, len(got))
	for _, d := range got {
		keys = append(keys, d.Key)
	}
	if want := []string{"changed", "only.a", "only.b"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("keys = %v, want %v", keys, want)
	}
	if *got[0].A != "a" || *got[0].B != "b" {
		t.Errorf("changed = %+v", got[0])
	}
	if got[1].B != nil || got[2].A != nil {
		t.Errorf("one-sided keys must have a nil side: %+v %+v", got[1], got[2])
	}
	if len(diffProperties(a, a)) != 0 {
		t.Error("a config compared with itself must have no differences")
	}
}

func TestTemplateParamsMergesStringsJSONAndObject(t *testing.T) {
	params, err := templateParams(`{"limit": 5, "prefix": "x"}`,
		[]string{"prefix=mail.", "code=0042", "eq=a=b"}, []string{"limit=10", `keys=["a"]`})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"limit": float64(10), "prefix": "mail.", "code": "0042",
		"eq": "a=b", "keys": []any{"a"}}
	if !reflect.DeepEqual(params, want) {
		t.Fatalf("params = %#v", params)
	}

	for _, bad := range [][]string{{"novalue"}, {"=x"}} {
		if _, err := templateParams("", bad, nil); err == nil {
			t.Errorf("-p %v should fail", bad)
		}
	}
	if _, err := templateParams("", nil, []string{"limit=ten"}); err == nil {
		t.Error("-j with invalid JSON should fail")
	}
	if _, err := templateParams("[1]", nil, nil); err == nil {
		t.Error("--params must be an object")
	}
}

func TestInstallNames(t *testing.T) {
	names, err := installNames([]string{"log", "hycli", "log"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"flex", "hycli", "impex", "log", "script"}; !reflect.DeepEqual(names,
		want) {
		t.Fatalf("names = %v", names)
	}
	if _, err := installNames(nil, false); err == nil {
		t.Error("no names and no --all should fail")
	}
	if _, err := installNames([]string{"../evil"}, false); err == nil {
		t.Error("unknown plugin names must be refused")
	}
}

func TestAttributeFlagsShowOnlyWhatIsNotable(t *testing.T) {
	plain := hac.TypeAttribute{Optional: true, Readable: true, Writable: true}
	if flags := attributeFlags(plain); flags != "" {
		t.Errorf("plain attribute flags = %q", flags)
	}
	key := hac.TypeAttribute{Unique: true, Readable: true, Initial: true}
	if flags := attributeFlags(key); flags != "unique,mandatory,initial,read-only" {
		t.Errorf("key attribute flags = %q", flags)
	}
}

func TestTemplateDescription(t *testing.T) {
	source := "// type_list: lists composed types.\n// Params:\n"
	if got := templateDescription("type_list", source); got != "lists composed types." {
		t.Errorf("description = %q", got)
	}
	if got := templateDescription("mine", "return 1\n"); got != "return 1" {
		t.Errorf("a template without a header shows its first line, got %q", got)
	}
}

func TestTakeLeadingClient(t *testing.T) {
	cases := []struct {
		in       []string
		selected string
		out      []string
	}{
		{[]string{"-c", "Prd", "script", "run", "-c", "x"}, "Prd", []string{"script", "run", "-c", "x"}},
		{[]string{"--client", "Prd", "flex", "query", "q"}, "Prd", []string{"flex", "query", "q"}},
		{[]string{"--client=Prd", "flex"}, "Prd", []string{"flex"}},
		{[]string{"-cPrd", "flex"}, "Prd", []string{"flex"}},
		{[]string{"flex", "query", "-c"}, "", []string{"flex", "query", "-c"}},
		{[]string{"-v"}, "", []string{"-v"}},
		{[]string{"__complete", "-c", "Prd", "flex", ""}, "Prd", []string{"__complete", "flex", ""}},
		{[]string{"__complete", "-c", ""}, "", []string{"__complete", "-c", ""}},
		{[]string{"-c"}, "", []string{"-c"}},
	}
	for _, tc := range cases {
		selected, out, err := takeLeadingClient(tc.in)
		if err != nil || selected != tc.selected || strings.Join(out, " ") != strings.Join(tc.out, " ") {
			t.Errorf("%q: got %q %q %v, want %q %q", tc.in, selected, out, err, tc.selected, tc.out)
		}
	}
	if _, _, err := takeLeadingClient([]string{"--client=", "flex"}); err == nil {
		t.Error("an empty --client= must be an error")
	}
}
