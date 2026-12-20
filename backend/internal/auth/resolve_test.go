package auth

import "testing"

func TestResolveSlug(t *testing.T) {
	s := &Service{opts: Options{BaseDomain: "hr.example.com", DefaultTenant: "main"}}
	cases := []struct{ explicit, host, want string }{
		{" Acme ", "beta.hr.example.com", "acme"},
		{"", "beta.hr.example.com:443", "beta"},
		{"", "a.b.hr.example.com", "main"},
		{"", "hr.example.com", "main"},
		{"", "evil.com", "main"},
	}
	for _, c := range cases {
		if got := s.resolveSlug(c.explicit, c.host); got != c.want {
			t.Errorf("resolveSlug(%q, %q) = %q, want %q", c.explicit, c.host, got, c.want)
		}
	}
}
