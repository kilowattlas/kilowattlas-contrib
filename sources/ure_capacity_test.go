package sources

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

// ureSheet makes a spreadsheet like URE's: the strings shared, the numbers
// not, a heading row first and the footnote's row last.
func ureSheet(t *testing.T, rows [][]string) []byte {
	t.Helper()
	var shared []string
	index := map[string]int{}
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	number := regexp.MustCompile(`^[0-9.]+$`)
	for r, row := range rows {
		fmt.Fprintf(&sheet, `<row r="%d">`, r+1)
		for c, text := range row {
			ref := fmt.Sprintf("%c%d", 'A'+c, r+1)
			switch {
			case text == "":
			case number.MatchString(text):
				fmt.Fprintf(&sheet, `<c r="%s"><v>%s</v></c>`, ref, text)
			default:
				i, ok := index[text]
				if !ok {
					i = len(shared)
					index[text] = i
					shared = append(shared, text)
				}
				fmt.Fprintf(&sheet, `<c r="%s" t="s"><v>%d</v></c>`, ref, i)
			}
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	var strs strings.Builder
	strs.WriteString(`<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	for _, s := range shared {
		strs.WriteString(`<si><t>` + s + `</t></si>`)
	}
	strs.WriteString(`</sst>`)
	var file bytes.Buffer
	w := zip.NewWriter(&file)
	for name, text := range map[string]string{"xl/sharedStrings.xml": strs.String(), "xl/worksheets/sheet1.xml": sheet.String()} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(text))
	}
	w.Close()
	return file.Bytes()
}

// Rows as in the real file of 2026-09-30 (the first five), then made-up
// ones for the cases the names have.
var ureRows = [][]string{
	{"Lp.", "DKN*", "Miejscwość \nlokalizacja instalacji*", "Województwo*", "Powiat*", "Gmina*", "Moc elektryczna** [MW]", "Rodzaj OZE"},
	{"1", "14", "Zabrze", "śląskie", "m. Zabrze", "M. Zabrze", "0.33400000000000002", "PVA"},
	{"2", "40", "Gorzów Wielkopolski", "lubuskie", "m. Gorzów Wielkopolski", "M. Gorzów Wielkopolski", "0.1", "PVA"},
	{"3", "40", "Gorzów Wielkopolski", "lubuskie", "m. Gorzów Wielkopolski", "M. Gorzów Wielkopolski", "0.1", "PVA"},
	{"4", "40", "Gorzów Wielkopolski", "lubuskie", "m. Gorzów Wielkopolski", "M. Gorzów Wielkopolski", "0.125", "PVA"},
	{"5", "77", "Łapsze Niżne", "małopolskie", "nowotarski", "Łapsze Niżne – gmina wiejska", "0.5", "WO"},
	{"6", "78", "Bochnia", "małopolskie", "bocheński", "Bochnia – gmina miejska", "1", "PVA"},
	{"7", "79", "Proszówki", "małopolskie", "bocheński", "Bochnia – gmina wiejska", "2", "PVA"},
	{"8", "80", "Kluczbork", "opolskie", "kluczborski", "Kluczbork – miasto", "0.25", "PVA"},
	{"9", "81", "Bąków", "opolskie", "kluczborski", "Kluczbork – obszar wiejski", "0.75", "PVA"},
	{"10", "82", "Warszawa", "mazowieckie", "m.st. Warszawa", "Rembertów – dzielnica", "0.2", "PVA"},
	{"11", "83", "Warszawa", "mazowieckie", "m.st. Warszawa", "M.st. Warszawa", "0.3", "PVA"},
	{"12", "84", "Wielbark", "warmińsko-mazurskie", "szczycieński", "Wielbark", "3", "PVA"},
	{"13", "85", "Gorzów Wielkopolski", "lubuskie", "gorzowski", "M. Gorzów Wielkopolski", "0.4", "PVA"},
	{"14", "86", "Skępe", "dolnośląskie", "Legnica", "Skępe – obszar wiejski", "3.19", "PVA"},
	{"*W przypadku instalacji podmiotów koncesjonowanych ..."},
}

func TestParseURECapacity(t *testing.T) {
	day := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)
	got, err := ParseURECapacity(ureSheet(t, ureRows), day)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		mw    float64
		units int
	}{
		"2478011": {0.334, 1}, // Zabrze
		"0861011": {0.725, 4}, // Gorzów Wielkopolski, one row under the powiat around it
		"1201011": {1, 1},     // Bochnia, the town
		"1201022": {2, 1},     // Bochnia, the rural gmina
		"1604023": {1, 2},     // Kluczbork, its town and its rural part
		"1465011": {0.5, 2},   // Warsaw, one row by district
		"2817083": {3, 1},     // Wielbark, a name alone
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(got), len(want), got)
	}
	for _, c := range got {
		w, ok := want[c.Municipality]
		if !ok || c.MW < w.mw-1e-9 || c.MW > w.mw+1e-9 || c.Units != w.units || !c.AsOf.Equal(day) || c.Country != "PL" || c.Kind != "solar" {
			t.Errorf("got %+v", c)
		}
	}
	if _, err := ParseURECapacity(ureSheet(t, [][]string{{"Lp.", "Gmina"}, {"1", "Bochnia"}}), day); err == nil {
		t.Error("a sheet without the headings must be an error")
	}
}

// The kind URE writes decides between two gminas of one name and nothing else.
func TestPolishMunicipalityCode(t *testing.T) {
	for _, c := range []struct{ voivodeship, powiat, gmina, want string }{
		{"małopolskie", "bocheński", "Bochnia – gmina miejska", "1201011"},
		{"małopolskie", "bocheński", "Bochnia – gmina wiejska", "1201022"},
		{"małopolskie", "bocheński", "Bochnia", "1201022"},
		{"warmińsko-mazurskie", "szczycieński", "Wielbark – gmina wiejska", "2817083"},
		{"dolnośląskie", "m. Wrocław ", "M. Wrocław", "0264011"},
		{"mazowieckie", "m.st. Warszawa", "M.st. Warszawa", "1465011"},
		{"opolskie", "kluczborski", "Kluczbork  –  gm. m.-w.", "1604023"},
		{"opolskie", "bocheński", "Kluczbork – gm. m.-w.", ""},
		{"", "", "", ""},
	} {
		if got := PolishMunicipalityCode(c.voivodeship, c.powiat, c.gmina); got != c.want {
			t.Errorf("%s, %s, %s: got %q, want %q", c.voivodeship, c.powiat, c.gmina, got, c.want)
		}
	}
}

// Every gmina once, with a code of seven digits that says its kind.
func TestPolishTERC(t *testing.T) {
	if len(polishTERC) != 2479 {
		t.Errorf("%d gminas, want 2479", len(polishTERC))
	}
	code := regexp.MustCompile(`^\d{6}[123]$`)
	seen := map[string]bool{}
	for key, c := range polishTERC {
		if !code.MatchString(c) || seen[c] || strings.HasSuffix(key, "|m") != strings.HasSuffix(c, "1") || strings.Count(key, "|") != 3 {
			t.Errorf("%s: %s", key, c)
		}
		seen[c] = true
	}
}

func TestParseUREPage(t *testing.T) {
	page := `<title>Instalacje odnawialnych źródeł energii - stan na 30 września 2026 r. - Potencjał krajowy OZE</title>
<a href="/download/9/16535/MAPAOZEna30092026nastroneURE.xlsx"><strong>Instalacje OZE - stan na 30 września 2026 r.</strong></a>
<a href="/download/9/16383/mapaozena30-06-2026.xlsx"><strong>Instalacje OZE - stan na 30 czerwca 2026 r.</strong></a>`
	link, day, err := ParseUREPage([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	if link != "/download/9/16535/MAPAOZEna30092026nastroneURE.xlsx" || !day.Equal(time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("got %s, %s", link, day)
	}
	if _, _, err := ParseUREPage([]byte(`<a href="/x.pdf">stan na 30 września 2026</a>`)); err == nil {
		t.Error("a page without a file must be an error")
	}
	if _, _, err := ParseUREPage([]byte(`<a href="/x.xlsx">plik</a>`)); err == nil {
		t.Error("a page without a day must be an error")
	}
}

// Two requests: the page, then the file it links to.
func TestURECapacityFetch(t *testing.T) {
	file := ureSheet(t, ureRows)
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if r.URL.Path == "/download/9/1/mapa.xlsx" {
			w.Write(file)
			return
		}
		fmt.Fprint(w, `<h2>Instalacje odnawialnych źródeł energii - stan na 31 grudnia 2026 r.</h2><a href="/download/9/1/mapa.xlsx">plik</a>`)
	}))
	defer srv.Close()
	c := NewURECapacityClient()
	c.pageURL = srv.URL + "/pl/oze/8108,dok.html"
	got, err := c.Fetch()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 7 || !got[0].AsOf.Equal(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("got %d rows: %+v", len(got), got)
	}
	if len(asked) != 2 || asked[1] != "/download/9/1/mapa.xlsx" {
		t.Errorf("asked %v", asked)
	}
}
