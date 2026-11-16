package poster

import "testing"

func TestValid(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"/posters/Cidade-de-Deus-2002.jpg", true},
		{"  /posters/x.jpg  ", true},
		{"Projetos/assets/posters/x.jpg", true},
		{"https://image.tmdb.org/t/p/w500/a.jpg", true},
		{"//evil.tld/x.jpg", false},
		{`/\evil.tld/x.jpg`, false},
		{`\\evil.tld\x.jpg`, false},
		{"javascript:alert(1)", false},
		{"data:image/png;base64,AAAA", false},
		{"http://image.tmdb.org/t/p/w500/a.jpg", false},
		{"https://evil.tld/x.jpg", false},
		{"/posters/../etc/passwd", false},
		{"/posters//x.jpg", false},
		{"/posters/", false},
		{"Projetos/assets/posters/", false},
		{"https://image.tmdb.org/", false},
		{"https://image.tmdb.org/../x", false},
		{"", false},
		{"poster.jpg", false},
	}
	for _, c := range cases {
		if got := Valid(c.in); got != c.want {
			t.Fatalf("Valid(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/posters/x.jpg", "/posters/x.jpg"},
		{"Projetos/assets/posters/x.jpg", "/posters/x.jpg"},
		{"https://image.tmdb.org/t/p/w500/a.jpg", "https://image.tmdb.org/t/p/w500/a.jpg"},
		{"//evil.tld/x.jpg", ""},
		{"/\\evil.tld/x.jpg", ""},
		{"javascript:alert(1)", ""},
		{"/posters/../x.jpg", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := Normalize(c.in); got != c.want {
			t.Fatalf("Normalize(%q) = %q, want %q", c.in, got, c.want)
		}
	}

	// idempotente: normalizar de novo não muda nada
	for _, c := range cases {
		if once := Normalize(c.in); Normalize(once) != once {
			t.Fatalf("Normalize não é idempotente para %q", c.in)
		}
	}
}
