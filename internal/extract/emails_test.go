package extract

import (
	"reflect"
	"testing"
)

func TestEmailsFromText(t *testing.T) {
	valid := []string{
		"admin@example.com",
		"jane.doe@sub.example.co.uk",
		"user+tag@example.org",
		"a_b-c@example-corp.io",
	}
	for _, v := range valid {
		got := EmailsFromText("please contact " + v + " today")
		if len(got) != 1 || got[0] != v {
			t.Errorf("EmailsFromText(...%q...) = %v, want [%s]", v, got, v)
		}
	}

	junk := []string{
		"not an email at all",
		"ignore @no-local.com here",
		"missing-at.example.com",
		"foo@bar",   // no dotted TLD
		"foo@bar.c", // TLD too short
		"visit http://example.com/path",
	}
	for _, j := range junk {
		if got := EmailsFromText(j); len(got) != 0 {
			t.Errorf("EmailsFromText(%q) = %v, want no matches", j, got)
		}
	}
}

func TestEmailsFromTextLowercases(t *testing.T) {
	got := EmailsFromText("Reach ADMIN@Example.COM now")
	want := []string{"admin@example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("EmailsFromText = %v, want %v", got, want)
	}
}

func TestEmailsFromMailto(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"mailto:admin@example.com", []string{"admin@example.com"}},
		{"mailto:Admin@Example.com?subject=Hi%20there", []string{"admin@example.com"}},
		{"mailto:a@x.com,b@y.org", []string{"a@x.com", "b@y.org"}},
		{"mailto:name%40example.com", []string{"name@example.com"}},
		{"https://example.com", nil},
		{"mailto:", nil},
		{"mailto:notanemail", nil},
	}
	for _, c := range cases {
		if got := EmailsFromMailto(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("EmailsFromMailto(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}
}

func TestEmailSetDedupAndOrder(t *testing.T) {
	s := NewEmailSet()
	s.AddText("ping admin@acme.test and sales@acme.test")
	s.AddMailto("mailto:ADMIN@acme.test") // case-insensitive duplicate of admin@acme.test
	s.AddText("new hire hr@acme.test")

	want := []string{"admin@acme.test", "sales@acme.test", "hr@acme.test"}
	if got := s.Emails(); !reflect.DeepEqual(got, want) {
		t.Errorf("Emails() = %v, want %v", got, want)
	}
	if s.Total() != 3 {
		t.Errorf("Total() = %d, want 3", s.Total())
	}
}
