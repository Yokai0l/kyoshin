package mutate

import (
	"reflect"
	"testing"
)

func TestLeet(t *testing.T) {
	cases := map[string]string{
		"password": "p@$$w0rd",
		"ACME":     "@CM3",
		"hello":    "h3ll0",
		"xyz":      "xyz",
	}
	for in, want := range cases {
		if got := Leet(in); got != want {
			t.Errorf("Leet(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCapitalize(t *testing.T) {
	cases := map[string]string{
		"acme":   "Acme",
		"Acme":   "Acme",
		"":       "",
		"ümlaut": "Ümlaut",
		"éa":     "Éa",
	}
	for in, want := range cases {
		if got := Capitalize(in); got != want {
			t.Errorf("Capitalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVariants(t *testing.T) {
	opts := Options{Years: []int{2024}, Leet: true, Capitalize: true, Suffixes: []string{"!", "123"}}
	got := Variants("acme", opts)
	want := []string{"acme", "Acme", "@cm3", "acme2024", "acme!", "acme123"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Variants(acme) = %v, want %v", got, want)
	}

	if got := Variants("", opts); got != nil {
		t.Errorf("Variants(\"\") = %v, want nil", got)
	}

	// Nothing to leet and already capitalized: the base is not duplicated.
	got2 := Variants("Zy", Options{Leet: true, Capitalize: true})
	if want2 := []string{"Zy"}; !reflect.DeepEqual(got2, want2) {
		t.Errorf("Variants(Zy) = %v, want %v", got2, want2)
	}
}

func TestExpandInheritsFrequencyMaxOnCollision(t *testing.T) {
	// Capitalize only: "foo" -> {foo, Foo}, "Foo" -> {Foo}. "Foo" is produced by
	// both, so it takes the higher of the two base counts.
	counts := map[string]int{"foo": 2, "Foo": 1}
	got := Expand(counts, Options{Capitalize: true})
	want := map[string]int{"foo": 2, "Foo": 2}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Expand = %v, want %v", got, want)
	}
}

func TestParseYears(t *testing.T) {
	ok := []struct {
		in   string
		want []int
	}{
		{"", nil},
		{"2024", []int{2024}},
		{"2019-2021", []int{2019, 2020, 2021}},
		{"2021-2019", []int{2019, 2020, 2021}},  // reversed range
		{"2023, 2021, 2021", []int{2021, 2023}}, // dedup + sort
		{"2020,2022-2023", []int{2020, 2022, 2023}},
		{"0,9999", []int{0, 9999}}, // endpoint bounds are inclusive
	}
	for _, c := range ok {
		got, err := ParseYears(c.in)
		if err != nil {
			t.Errorf("ParseYears(%q): unexpected error %v", c.in, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("ParseYears(%q) = %v, want %v", c.in, got, c.want)
		}
	}

	bad := []string{
		"20x4", "2019-", "-2020", "2019-2024-2025",
		"1-100000",  // endpoint above maxYear
		"99999",     // single year above maxYear
		"1000-9999", // valid endpoints but span exceeds maxYearSpan
		"5--150",    // negative endpoint: Cut splits on the first '-'
	}
	for _, in := range bad {
		if _, err := ParseYears(in); err == nil {
			t.Errorf("ParseYears(%q): want error, got nil", in)
		}
	}
}
