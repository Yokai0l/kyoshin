package extract

import (
	"reflect"
	"testing"
)

func TestUsernameSetFromEmails(t *testing.T) {
	s := NewUsernameSet()
	s.AddEmail("john.doe@example.com")
	s.AddEmail("info@example.com")
	s.AddEmail("jane+newsletter@example.org") // +tag: keep full and the base
	s.AddEmail("JOHN.DOE@example.com")        // case-insensitive duplicate
	s.AddEmail("noatsign")                    // ignored: no @
	s.AddEmail("@leading")                    // ignored: empty local part

	want := []string{"john.doe", "info", "jane+newsletter", "jane"}
	if got := s.Usernames(); !reflect.DeepEqual(got, want) {
		t.Errorf("Usernames() = %v, want %v", got, want)
	}
}

func TestUsernameSetFromNames(t *testing.T) {
	cases := []struct {
		name string
		want []string
	}{
		{"John Doe", []string{"john.doe", "jdoe", "j.doe", "johnd"}},
		{"Jane Q. Public", []string{"jane.public", "jpublic", "j.public", "janep"}}, // middle dropped
		{"O'Brien Smith", []string{"obrien.smith", "osmith", "o.smith", "obriens"}}, // punctuation stripped
		{"Ólafur Páll", []string{"ólafur.páll", "ópáll", "ó.páll", "ólafurp"}},      // multi-byte initials
		{"Cher", []string{"cher"}},
		{"   ", nil},
	}
	for _, c := range cases {
		s := NewUsernameSet()
		s.AddName(c.name)
		got := s.Usernames()
		if len(c.want) == 0 {
			if len(got) != 0 {
				t.Errorf("AddName(%q) = %v, want none", c.name, got)
			}
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("AddName(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestUsernameSetDedupAndOrder(t *testing.T) {
	s := NewUsernameSet()
	s.AddEmail("admin@acme.test")
	s.AddName("Ada Admin")        // ada.admin, aadmin, a.admin, adaa — none equal "admin"
	s.AddEmail("ADMIN@acme.test") // duplicate of admin

	want := []string{"admin", "ada.admin", "aadmin", "a.admin", "adaa"}
	if got := s.Usernames(); !reflect.DeepEqual(got, want) {
		t.Errorf("Usernames() = %v, want %v", got, want)
	}
	if s.Total() != 5 {
		t.Errorf("Total() = %d, want 5", s.Total())
	}
}
