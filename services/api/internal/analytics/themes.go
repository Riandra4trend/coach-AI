package analytics

import (
	"net/http"
	"sort"
	"strings"
	"unicode"

	"github.com/football-coach-ai/api/internal/httpx"
)

// Theme is one training-balance category and the English and Indonesian keywords that place a
// session in it. Keywords are matched against a session's title and primary objective only.
//
// Matching rules, applied the same way every time:
//   - Text is lower-cased and split into words on anything that is not a letter or digit, so
//     "Build-up", "build up" and "BUILD UP" are the same, and "1v1" stays one word.
//   - A keyword matches whole words. A trailing "*" matches any word starting with that stem:
//     "press*" matches press, pressing and pressure.
//   - Longer keywords are tried first and consume the words they match, so "counter attack"
//     counts as Transition without also counting "attack" as Attacking play, and
//     "membangun serangan" counts as Build-up without "serangan" counting as attacking.
//   - Neutral phrases ("under pressure", "four corners") are consumed without assigning a theme.
//   - A session can belong to several themes. Other applies only when no specific theme matched,
//     and a session matching nothing is unclassified rather than guessed.
type Theme struct {
	Key      string   `json:"theme"`
	Label    string   `json:"label"`
	Keywords []string `json:"keywords"`
}

const otherTheme = "OTHER"

var themes = []Theme{
	{Key: "BUILD_UP", Label: "Build-up", Keywords: []string{
		"build up", "buildup", "building up", "build out", "build from the back", "building from the back",
		"play out from the back", "playing out from the back", "playing out", "play out", "first phase",
		"possession*", "in possession", "keep ball", "keep the ball", "keeping the ball", "ball retention",
		"retain possession", "retaining possession", "rondo*", "passing", "pass and move", "receiving",
		"circulation", "speed of play", "tempo",
		"membangun serangan", "bangun serangan", "membangun permainan", "bermain dari belakang",
		"main dari belakang", "keluar dari tekanan", "penguasaan bola", "menguasai bola", "mempertahankan bola",
		"umpan pendek", "operan*", "mengoper", "menerima bola", "fase pertama", "fase awal",
		"kecepatan bermain", "tempo permainan",
	}},
	{Key: "ATTACKING", Label: "Attacking play / Progression", Keywords: []string{
		"attack*", "progress*", "final third", "penetrat*", "chance creation", "creating chances", "create chances",
		"combination*", "overlap*", "underlap*", "wing play", "wide play", "width", "crossing", "crosses",
		"through ball*", "through pass*", "third man*", "breaking lines", "line breaking", "between the lines",
		"switch of play", "switching play", "switch play", "in behind", "forward run*", "support play",
		"overload*", "2v1", "3v2", "playmaking",
		"menyerang", "serangan", "penyerangan", "sepertiga akhir", "progresi*", "progresif", "menciptakan peluang",
		"kreasi peluang", "umpan terobosan", "kombinasi", "umpan silang", "melebar", "penetrasi",
		"lari ke belakang",
	}},
	{Key: "FINISHING", Label: "Finishing", Keywords: []string{
		"finish*", "shoot*", "shot*", "scoring", "score goals", "goal scoring", "goalscoring", "striking",
		"strike*", "in front of goal", "volley*", "penalty box", "penalty area", "attacking the box", "box entries",
		"penyelesaian akhir", "penyelesaian", "menembak", "tembakan", "mencetak gol", "cetak gol",
		"tendangan ke gawang", "kotak penalti", "di depan gawang",
	}},
	{Key: "ONE_V_ONE", Label: "1v1", Keywords: []string{
		"1v1*", "1 v 1", "1vs1", "1 vs 1", "1 on 1", "one v one", "one vs one", "one versus one", "one on one",
		"one against one", "dribbl*", "take on*", "taking on", "beat a defender", "beating a defender",
		"beat the defender", "beating the defender", "beat an opponent", "isolation*", "duel*", "feint*",
		"skill move*", "ball carrying", "carrying the ball", "running with the ball", "running with ball",
		"1 lawan 1", "satu lawan satu", "menggiring*", "giring bola", "dribel", "melewati lawan",
		"mengalahkan lawan", "membawa bola",
	}},
	{Key: "DEFENDING", Label: "Defending / Pressing", Keywords: []string{
		"defen*", "press*", "high press", "low block", "mid block", "high block", "compact*", "tackl*",
		"intercept*", "marking", "man marking", "zonal marking", "cover and balance", "covering",
		"win the ball", "winning the ball", "win the ball back", "win back the ball", "ball winning",
		"win possession", "winning possession", "win back possession", "winning back possession",
		"ball recover*", "recovery run*", "out of possession", "without the ball", "clearance*", "goal side",
		"goalside",
		"bertahan", "pertahanan", "menekan", "tekanan", "merebut bola", "rebut bola", "blok rendah",
		"blok tengah", "blok tinggi", "menjaga", "penjagaan", "mengawal", "kawalan", "tekel", "intersep*",
		"tanpa bola", "tidak menguasai bola",
	}},
	{Key: "TRANSITION", Label: "Transition", Keywords: []string{
		"transition*", "attacking transition", "defensive transition", "counter attack*", "counterattack*",
		"counter press*", "counterpress*", "gegenpress*", "fast break*", "quick break*", "break away",
		"breakaway*", "regain*", "regain possession", "regaining possession", "rest defence", "rest defense",
		"losing the ball", "lose the ball", "loss of possession", "losing possession", "lose possession",
		"after winning the ball", "defence to attack", "defense to attack", "attack to defence",
		"attack to defense",
		"transisi*", "transisi menyerang", "transisi bertahan", "serangan balik", "serangan cepat",
		"pressing balik", "merebut kembali", "kehilangan bola", "setelah merebut bola",
		"dari bertahan ke menyerang", "dari menyerang ke bertahan",
	}},
	{Key: "SET_PIECES", Label: "Set pieces", Keywords: []string{
		"set piece*", "setpiece*", "set play*", "dead ball*", "corners", "corner kick*", "corner routine*",
		"free kick*", "freekick*", "throw in*", "penalt*", "goal kick*", "restart*", "kick off*", "kickoff*",
		"bola mati", "situasi bola mati", "tendangan sudut", "sepak pojok", "tendangan pojok", "tendangan bebas",
		"lemparan ke dalam", "lemparan dalam", "penalti", "tendangan penalti", "tendangan gawang", "sepak mula",
	}},
	{Key: "GOALKEEPING", Label: "Goalkeeping", Keywords: []string{
		"goalkeep*", "goalie*", "keeper*", "gk", "gks", "shot stopping", "shotstopping", "handling", "diving",
		"dive*", "catching", "claiming", "claiming crosses", "parry*", "parrying", "save*", "distribution",
		"penjaga gawang", "kiper*", "menangkap bola", "tangkapan", "penyelamatan", "menepis", "tepisan",
		"distribusi",
	}},
	{Key: "PHYSICAL", Label: "Physical / Conditioning", Keywords: []string{
		"physical*", "conditioning", "fitness", "endurance", "aerobic", "anaerobic", "speed", "sprint*", "agility",
		"acceleration", "deceleration", "strength", "power", "plyometric*", "plyo*", "injury prevention",
		"prehab*", "fifa 11", "saq", "stamina", "interval*", "high intensity", "hiit", "repeated sprint*",
		"change of direction", "coordination", "athletic*", "jumping", "core stability", "press ups",
		"push ups", "gym", "weights",
		"fisik", "kondisi fisik", "kebugaran", "daya tahan", "kecepatan", "kelincahan", "kekuatan",
		"koordinasi", "latihan beban", "pencegahan cedera", "akselerasi", "daya ledak",
	}},
	{Key: "RECOVERY", Label: "Recovery", Keywords: []string{
		"recovery", "recover", "active recovery", "regeneration", "regen", "rest day", "active rest",
		"cool down", "cooldown", "stretch*", "mobility", "light session", "foam roll*", "pool session", "yoga",
		"restoration", "deload*", "taper*", "flexibility", "post match",
		"pemulihan", "peregangan", "istirahat aktif", "pendinginan", "latihan ringan", "regenerasi",
		"relaksasi", "kelenturan", "fleksibilitas",
	}},
	{Key: otherTheme, Label: "Other", Keywords: []string{
		"technique", "technical", "ball mastery", "first touch", "ball control", "match play", "game play",
		"small sided game*", "small sided", "ssg*", "scrimmage*", "conditioned game*", "match preparation",
		"match prep", "game day", "matchday", "tactical", "tactic*", "team shape", "shape", "formation*",
		"communication", "leadership", "decision making", "scanning", "awareness", "psycholog*", "mental*",
		"confidence", "fun", "festival", "futsal", "video", "analysis", "team building", "teamwork", "heading",
		"juggling", "games",
		"teknik*", "kontrol bola", "sentuhan pertama", "permainan", "pertandingan", "game", "taktik*",
		"strategi", "pengambilan keputusan", "komunikasi", "mental", "kepercayaan diri", "kerja sama",
		"kerjasama", "persiapan pertandingan", "analisis video", "formasi", "bentuk tim", "sundulan",
	}},
}

// neutralPhrases are consumed before any theme keyword so common wording does not skew a theme:
// "under pressure" is not a pressing session and "four corners" is not a set-piece session.
var neutralPhrases = []string{
	"under pressure", "with pressure", "without pressure", "no pressure", "di bawah tekanan", "tanpa tekanan",
	"four corners", "4 corners", "four corner", "4 corner", "empat sudut",
}

type keyword struct {
	theme  int // index into themes, or -1 for a neutral phrase
	words  []string
	prefix bool
	size   int
}

var keywords = compileKeywords()

func compileKeywords() []keyword {
	var list []keyword
	add := func(theme int, raw string) {
		prefix := strings.HasSuffix(raw, "*")
		words := words(strings.TrimSuffix(raw, "*"))
		if len(words) == 0 {
			return
		}
		list = append(list, keyword{theme: theme, words: words, prefix: prefix, size: len(strings.Join(words, " "))})
	}
	for _, phrase := range neutralPhrases {
		add(-1, phrase)
	}
	for index, theme := range themes {
		for _, raw := range theme.Keywords {
			add(index, raw)
		}
	}
	// Longest first; ties resolved by neutral-before-theme, theme order, then exact-before-prefix,
	// so the result never depends on map or slice iteration accidents.
	sort.SliceStable(list, func(a, b int) bool {
		if list[a].size != list[b].size {
			return list[a].size > list[b].size
		}
		if list[a].theme != list[b].theme {
			return list[a].theme < list[b].theme
		}
		return !list[a].prefix && list[b].prefix
	})
	return list
}

// words lower-cases text and splits it on anything that is not a letter or a digit.
func words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// classify returns the theme keys a session's text matches, in catalogue order.
func classify(texts ...string) []string {
	tokens := words(strings.Join(texts, " \n "))
	used := make([]bool, len(tokens))
	found := make([]bool, len(themes))
	for _, kw := range keywords {
		n := len(kw.words)
	scan:
		for start := 0; start+n <= len(tokens); start++ {
			for offset, word := range kw.words {
				index := start + offset
				if used[index] {
					continue scan
				}
				last := offset == n-1
				if tokens[index] != word && !(last && kw.prefix && strings.HasPrefix(tokens[index], word)) {
					continue scan
				}
			}
			for offset := range kw.words {
				used[start+offset] = true
			}
			if kw.theme >= 0 {
				found[kw.theme] = true
			}
		}
	}
	result := make([]string, 0, 2)
	for index, theme := range themes {
		if found[index] && theme.Key != otherTheme {
			result = append(result, theme.Key)
		}
	}
	if len(result) == 0 {
		for index, theme := range themes {
			if found[index] && theme.Key == otherTheme {
				result = append(result, otherTheme)
			}
		}
	}
	return result
}

// themeCatalog publishes the classifier so the interface can show coaches exactly how a session
// was placed in a theme.
func (s *Service) themeCatalog(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, 200, map[string]any{
		"method": "keyword", "fields": []string{"title", "primary_objective"},
		"neutral_phrases": neutralPhrases, "items": themes,
	})
}
