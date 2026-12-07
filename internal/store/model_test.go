package store

import (
	"reflect"
	"testing"
)

func TestNormalizeTags(t *testing.T) {
	got, err := NormalizeTags([]string{"#GoLang", "golang", "  SQLite ", "##Self Hosted", "", "#", "ÉTÉ"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"golang", "sqlite", "selfhosted", "été"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if _, err := NormalizeTags([]string{"c++"}); err == nil {
		t.Fatal("expected error")
	}
	if got, _ := NormalizeTags(nil); got == nil || len(got) != 0 {
		t.Fatal("want empty non-nil slice")
	}
}

func TestFormatCopyText(t *testing.T) {
	cases := []struct {
		body string
		tags []string
		want string
	}{
		{"Hello", nil, "Hello"},
		{"Hello  \n", []string{"a", "b"}, "Hello\n\n#a #b"},
		{"Loving #Go", []string{"go", "sqlite"}, "Loving #Go\n\n#sqlite"},
		{"All here #a #b", []string{"a", "b"}, "All here #a #b"},
	}
	for _, c := range cases {
		if got := FormatCopyText(c.body, c.tags); got != c.want {
			t.Errorf("FormatCopyText(%q, %v) = %q, want %q", c.body, c.tags, got, c.want)
		}
	}
}
