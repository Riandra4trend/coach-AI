package analytics

import (
	"reflect"
	"strings"
	"testing"
)

func TestClassifyEnglishAndIndonesian(t *testing.T) {
	cases := []struct {
		title, objective string
		want             []string
	}{
		// English
		{"Playing out from the back", "Build-up under pressure against a high press", []string{"BUILD_UP", "DEFENDING"}},
		{"Rondo 4v2", "Keep the ball and support angles", []string{"BUILD_UP"}},
		{"Counter-attack after regaining possession", "Attack fast in the first five seconds", []string{"ATTACKING", "TRANSITION"}},
		{"Finishing", "Shooting from inside the penalty area", []string{"FINISHING"}},
		{"1v1 take-ons", "Beat the defender with a feint", []string{"ONE_V_ONE"}},
		{"Defending set pieces", "Zonal marking at corners", []string{"DEFENDING", "SET_PIECES"}},
		{"GK session", "Shot stopping and handling", []string{"GOALKEEPING"}},
		{"Speed and agility", "Repeated sprints and change of direction", []string{"PHYSICAL"}},
		{"Recovery", "Mobility and stretching the day after the match", []string{"RECOVERY"}},
		{"Ball recoveries in midfield", "Win the ball back quickly", []string{"DEFENDING"}},
		{"Four corners rondo", "Passing and receiving", []string{"BUILD_UP"}},
		{"Speed of play", "Quick circulation in possession", []string{"BUILD_UP"}},
		{"Small-sided games", "Decision making", []string{"OTHER"}},
		{"Finishing technique", "Striking the ball cleanly", []string{"FINISHING"}},
		{"Defensive transition", "Rest defence and counter-pressing", []string{"TRANSITION"}},
		// Indonesian
		{"Membangun serangan dari belakang", "Keluar dari tekanan lawan", []string{"BUILD_UP"}},
		{"Serangan balik cepat", "Transisi menyerang setelah merebut bola", []string{"TRANSITION"}},
		{"Penyelesaian akhir", "Menembak di depan gawang", []string{"FINISHING"}},
		{"Satu lawan satu", "Menggiring bola melewati lawan", []string{"ONE_V_ONE"}},
		{"Bertahan", "Pressing tinggi dan blok rendah", []string{"DEFENDING"}},
		{"Situasi bola mati", "Tendangan sudut dan tendangan bebas", []string{"SET_PIECES"}},
		{"Latihan kiper", "Penyelamatan dan distribusi", []string{"GOALKEEPING"}},
		{"Kondisi fisik", "Kecepatan dan kelincahan", []string{"PHYSICAL"}},
		{"Pemulihan", "Peregangan dan pendinginan", []string{"RECOVERY"}},
		{"Transisi bertahan", "Setelah kehilangan bola", []string{"TRANSITION"}},
		{"Permainan kecil", "Pengambilan keputusan", []string{"OTHER"}},
		{"Operan pendek", "Tempo permainan dan penguasaan bola", []string{"BUILD_UP"}},
		// Nothing recognisable is left unclassified rather than guessed.
		{"Tuesday session", "Team", nil},
		{"", "", nil},
	}
	for _, tc := range cases {
		got := classify(tc.title, tc.objective)
		if len(got) == 0 && len(tc.want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("classify(%q, %q) = %v, want %v", tc.title, tc.objective, got, tc.want)
		}
	}
}

func TestClassifyIsCaseAndPunctuationInsensitive(t *testing.T) {
	a := classify("BUILD-UP!!", "")
	b := classify("build up", "")
	c := classify("Build  Up", "")
	if !reflect.DeepEqual(a, b) || !reflect.DeepEqual(b, c) || len(a) != 1 || a[0] != "BUILD_UP" {
		t.Fatalf("expected identical BUILD_UP results, got %v %v %v", a, b, c)
	}
	if got := classify("1-v-1 duels", ""); !reflect.DeepEqual(got, []string{"ONE_V_ONE"}) {
		t.Fatalf("1-v-1: %v", got)
	}
}

func TestClassifyPrefixOnlyMatchesWordStarts(t *testing.T) {
	// "press*" must not match inside another word, and "keeper*" must not match "keep".
	if got := classify("Impressive keep ball", ""); !reflect.DeepEqual(got, []string{"BUILD_UP"}) {
		t.Fatalf("got %v", got)
	}
}

func TestThemeCatalogueIsWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for _, theme := range themes {
		if seen[theme.Key] || theme.Label == "" || len(theme.Keywords) == 0 {
			t.Fatalf("theme %q is duplicated or incomplete", theme.Key)
		}
		seen[theme.Key] = true
		for _, keyword := range theme.Keywords {
			if keyword != strings.ToLower(keyword) || strings.TrimSpace(keyword) != keyword {
				t.Fatalf("keyword %q in %s must be lower-case and trimmed", keyword, theme.Key)
			}
			if strings.Contains(strings.TrimSuffix(keyword, "*"), "*") {
				t.Fatalf("keyword %q may only use * at the end", keyword)
			}
		}
	}
	for _, key := range []string{"BUILD_UP", "ATTACKING", "FINISHING", "ONE_V_ONE", "DEFENDING", "TRANSITION",
		"SET_PIECES", "GOALKEEPING", "PHYSICAL", "RECOVERY", "OTHER"} {
		if !seen[key] {
			t.Fatalf("missing theme %s", key)
		}
	}
	if themes[len(themes)-1].Key != otherTheme {
		t.Fatal("OTHER must be last so it reads as the fallback")
	}
}

func TestKeywordOrderIsDeterministic(t *testing.T) {
	first := compileKeywords()
	for i := 0; i < 5; i++ {
		if !reflect.DeepEqual(first, compileKeywords()) {
			t.Fatal("keyword compilation must be deterministic")
		}
	}
	for i := 1; i < len(first); i++ {
		if first[i-1].size < first[i].size {
			t.Fatalf("keywords must be ordered longest first: %v before %v", first[i-1].words, first[i].words)
		}
	}
}
