package jsonv

import (
	"math"
	"testing"
)

func TestFormatFloat(t *testing.T) {
	cases := map[float64]string{
		0:                    "0",
		2:                    "2",
		0.283676:             "0.283676",
		0.0001:               "0.0001",
		0.00001:              "1e-05",
		1e16:                 "1e+16",
		1e15:                 "1e+15",
		1.5e-7:               "1.5e-07",
		123456789012345678.0: "1.2345678901234568e+17",
		0.42:                 "0.42",
		-0.5:                 "-0.5",
	}
	for value, want := range cases {
		if got := FormatFloat(value); got != want {
			t.Errorf("FormatFloat(%v) = %q, will %q", value, got, want)
		}
	}
}

func TestMarshalIndent(t *testing.T) {
	object := New().
		Set("a", int64(1)).
		Set("b", Array{int64(1), New().Set("c", int64(2))}).
		Set("d", New()).
		Set("e", Array{}).
		Set("u", "ä\t\"x\" \\").
		Set("f", 2.0)
	want := "{\n" +
		"  \"a\": 1,\n" +
		"  \"b\": [\n" +
		"    1,\n" +
		"    {\n" +
		"      \"c\": 2\n" +
		"    }\n" +
		"  ],\n" +
		"  \"d\": {},\n" +
		"  \"e\": [],\n" +
		"  \"u\": \"ä\\t\\\"x\\\" \\\\\",\n" +
		"  \"f\": 2\n" +
		"}"
	got, err := MarshalString(object)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("Marshal =\n%s\nwill\n%s", got, want)
	}
}

func TestMarshalEscapesNoHTML(t *testing.T) {
	got, err := MarshalString(New().Set("html", "<a>&</a>"))
	if err != nil {
		t.Fatal(err)
	}
	if got != "{\n  \"html\": \"<a>&</a>\"\n}" {
		t.Fatalf("Marshal = %s", got)
	}
}

func TestMarshalRejectsNaN(t *testing.T) {
	if _, err := Marshal(New().Set("n", math.NaN())); err == nil {
		t.Fatal("NaN wurde geschrieben")
	}
}

func TestParseKeepsOrderAndNumberKinds(t *testing.T) {
	parsed, err := Parse([]byte(`{"z":1,"a":2.5,"n":null,"l":[true,"x"]}`))
	if err != nil {
		t.Fatal(err)
	}
	object, ok := parsed.(*Object)
	if !ok {
		t.Fatalf("Parse = %T", parsed)
	}
	keys := object.Keys()
	if len(keys) != 4 || keys[0] != "z" || keys[3] != "l" {
		t.Fatalf("Reihenfolge = %v", keys)
	}
	if value, _ := object.Get("z"); value != int64(1) {
		t.Errorf("z = %#v, will int64(1)", value)
	}
	if value, _ := object.Get("a"); value != 2.5 {
		t.Errorf("a = %#v, will 2.5", value)
	}
	object.Set("z", int64(9))
	if object.Keys()[0] != "z" {
		t.Errorf("Position nach Set = %v", object.Keys())
	}
}

func TestScalarText(t *testing.T) {
	cases := []struct {
		value Value
		want  string
	}{
		{String("abc"), "abc"},
		{Integer(3), "3"},
		{Boolean(true), "true"},
		{Boolean(false), "false"},
		{Nil(), ""},
	}
	for _, test := range cases {
		got, err := test.value.ScalarText()
		if err != nil {
			t.Fatalf("ScalarText(%v): %v", test.value, err)
		}
		if got != test.want {
			t.Errorf("ScalarText(%v) = %q, will %q", test.value, got, test.want)
		}
	}
	if _, err := List(nil).ScalarText(); err == nil {
		t.Error("Liste wurde als Text ausgegeben")
	}
}

func TestMarshalCompact(t *testing.T) {
	object := New().
		Set("a", int64(1)).
		Set("b", Array{int64(1), New().Set("c", int64(2))}).
		Set("d", New()).
		Set("e", Array{}).
		Set("u", "ä\t\"x\" \\").
		Set("f", 2.0).
		Set("r", RawNumber("1e+16"))
	want := `{"a":1,"b":[1,{"c":2}],"d":{},"e":[],"u":"ä\t\"x\" \\","f":2,"r":1e+16}`
	got, err := MarshalCompact(object)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("MarshalCompact =\n%s\nwill\n%s", got, want)
	}
}

func TestMarshalLineAddsNewline(t *testing.T) {
	line, err := MarshalLine(New().Set("a", 1))
	if err != nil {
		t.Fatal(err)
	}
	if line != "{\"a\":1}\n" {
		t.Fatalf("MarshalLine = %q", line)
	}
}

func TestOrderedValueUsesTheSameEncoder(t *testing.T) {
	value, err := Decode([]byte(`{"a": 2.0, "b": 10, "c": [1e16, "ä"], "d": {"e": null}}`))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n" +
		"  \"a\": 2,\n" +
		"  \"b\": 10,\n" +
		"  \"c\": [\n" +
		"    1e+16,\n" +
		"    \"ä\"\n" +
		"  ],\n" +
		"  \"d\": {\n" +
		"    \"e\": null\n" +
		"  }\n" +
		"}"
	if got := string(Dump(value)); got != want {
		t.Fatalf("Dump =\n%s\nwill\n%s", got, want)
	}
	compact, err := MarshalCompact(value)
	if err != nil {
		t.Fatal(err)
	}
	if string(compact) != `{"a":2,"b":10,"c":[1e+16,"ä"],"d":{"e":null}}` {
		t.Fatalf("MarshalCompact = %s", compact)
	}
}
