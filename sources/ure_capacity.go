package sources

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Poland's installed solar capacity per municipality (gmina), from the
// Energy Regulatory Office (Urząd Regulacji Energetyki, URE): the list of
// renewable installations behind its "Mapa OZE", one spreadsheet a quarter.
// Re-use is free under URE's terms for public sector information: name URE
// as the source and the time the data was taken, and say that it was
// processed (here: the solar installations summed per gmina).
//
// The list leaves out micro-installations (up to 50 kW), the roofs of
// households among them, as its own footnote says: it is about half of
// Poland's solar capacity, the half of the larger plants. No public source
// has the micro-installations per gmina.
//
// A row is one installation with its voivodeship, powiat and gmina by name
// and no code, so the TERYT codes come from the list in ure_terc.go. A row
// whose three names do not go together (some do not) is left out.
//
// Two requests, no key: the page, for the newest file's link and day, and
// the file (about 600 kB).

const ureCapacityURL = "https://www.ure.gov.pl/pl/oze/potencjal-krajowy-oze/8108,Instalacje-odnawialnych-zrodel-energii.html"

// URECapacityClient reads the page and downloads the file.
type URECapacityClient struct {
	pageURL string
	client  *http.Client
}

// NewURECapacityClient creates the client.
func NewURECapacityClient() *URECapacityClient {
	return &URECapacityClient{pageURL: ureCapacityURL, client: &http.Client{Timeout: 120 * time.Second}}
}

// Fetch finds the newest file on the page and reads it.
func (s *URECapacityClient) Fetch() ([]MunicipalCapacity, error) {
	page, err := s.get(s.pageURL)
	if err != nil {
		return nil, err
	}
	link, asOf, err := ParseUREPage(page)
	if err != nil {
		return nil, err
	}
	base, err := url.Parse(s.pageURL)
	if err != nil {
		return nil, err
	}
	ref, err := url.Parse(link)
	if err != nil {
		return nil, err
	}
	file, err := s.get(base.ResolveReference(ref).String())
	if err != nil {
		return nil, err
	}
	return ParseURECapacity(file, asOf)
}

func (s *URECapacityClient) get(address string) ([]byte, error) {
	resp, err := s.client.Get(address)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, address)
	}
	return body, nil
}

var (
	ureFileLink = regexp.MustCompile(`href="([^"]+\.xlsx)"`)
	ureAsOf     = regexp.MustCompile(`stan na (\d{1,2}) (\pL+) (\d{4})`)
)

// The months as the page writes them in a date.
var polishMonths = map[string]time.Month{
	"stycznia": time.January, "lutego": time.February, "marca": time.March, "kwietnia": time.April,
	"maja": time.May, "czerwca": time.June, "lipca": time.July, "sierpnia": time.August,
	"września": time.September, "października": time.October, "listopada": time.November, "grudnia": time.December,
}

// ParseUREPage finds the newest file's link, the first on the page, and the
// day its figures are for, from the page's heading ("stan na 30 września
// 2026 r.").
func ParseUREPage(page []byte) (link string, asOf time.Time, err error) {
	m := ureFileLink.FindSubmatch(page)
	if m == nil {
		return "", asOf, fmt.Errorf("no xlsx link on the page")
	}
	d := ureAsOf.FindSubmatch(page)
	if d == nil {
		return "", asOf, fmt.Errorf("no day (\"stan na ...\") on the page")
	}
	month, ok := polishMonths[strings.ToLower(string(d[2]))]
	if !ok {
		return "", asOf, fmt.Errorf("%q is no month", d[2])
	}
	day, _ := strconv.Atoi(string(d[1]))
	year, _ := strconv.Atoi(string(d[3]))
	return string(m[1]), time.Date(year, month, day, 0, 0, 0, 0, time.UTC), nil
}

// ParseURECapacity reads the spreadsheet into the gminas' solar figures:
// the rows of kind PVA, summed per gmina. The columns are found by their
// headings.
func ParseURECapacity(file []byte, asOf time.Time) ([]MunicipalCapacity, error) {
	rows, err := readXLSXRows(file)
	if err != nil {
		return nil, err
	}
	col := map[string]string{}
	sums := map[string]*MunicipalCapacity{}
	for _, row := range rows {
		if len(col) == 0 {
			// The heading row: "Województwo*", "Powiat*", "Gmina*",
			// "Moc elektryczna** [MW]", "Rodzaj OZE".
			found := map[string]string{}
			for letter, text := range row {
				for _, name := range []string{"Województwo", "Powiat", "Gmina", "Moc elektryczna", "Rodzaj OZE"} {
					if strings.HasPrefix(strings.TrimSpace(text), name) {
						found[name] = letter
					}
				}
			}
			if len(found) == 5 {
				col = found
			}
			continue
		}
		if strings.TrimSpace(row[col["Rodzaj OZE"]]) != "PVA" {
			continue
		}
		mw, err := strconv.ParseFloat(strings.TrimSpace(row[col["Moc elektryczna"]]), 64)
		if err != nil || mw <= 0 {
			continue
		}
		code := PolishMunicipalityCode(row[col["Województwo"]], row[col["Powiat"]], row[col["Gmina"]])
		if code == "" {
			continue
		}
		c := sums[code]
		if c == nil {
			c = &MunicipalCapacity{Country: "PL", Municipality: code, Kind: "solar", AsOf: asOf}
			sums[code] = c
		}
		c.MW += mw
		c.Units++
	}
	if len(col) == 0 {
		return nil, fmt.Errorf("not the list of installations: no row with the headings Województwo, Powiat, Gmina, Moc elektryczna, Rodzaj OZE")
	}
	out := make([]MunicipalCapacity, 0, len(sums))
	for _, c := range sums {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Municipality < out[j].Municipality })
	return out, nil
}

// The kinds of gmina, or of a part of one, that URE writes after the name.
var ureGminaKinds = []string{" - gmina wiejska", " - gmina miejska", " - gm. m.-w.", " - miasto", " - obszar wiejski", " - dzielnica"}

// PolishMunicipalityCode gives the TERYT code of the gmina that URE names
// with its voivodeship and powiat, or "" if there is none.
//
// URE writes "Bochnia – gmina miejska" and "Bochnia – gmina wiejska" (two
// gminas), "Kluczbork – miasto" and "Kluczbork – obszar wiejski" (the two
// parts of one urban-rural gmina, which get the gmina's code), "M. Zabrze"
// (a city that is its own powiat), "Rembertów – dzielnica" (a district of
// Warsaw, which gets Warsaw's code) and now and then a name alone. The kind
// written is not always the gmina's kind today (a village that became a
// town), so it only decides between two gminas of the same name.
func PolishMunicipalityCode(voivodeship, powiat, gmina string) string {
	w, p, g := urePlain(voivodeship), urePlain(powiat), urePlain(gmina)
	if city, ok := ureCity(p); ok {
		// A city that is its own powiat is one gmina.
		return polishTERC[w+"|"+city+"|"+city+"|m"]
	}
	if city, ok := ureCity(g); ok {
		// The city under the powiat around it, of the same name.
		return polishTERC[w+"|"+city+"|"+city+"|m"]
	}
	urban := strings.HasSuffix(g, " - gmina miejska")
	for _, kind := range ureGminaKinds {
		g = strings.TrimSuffix(g, kind)
	}
	key := w + "|" + p + "|" + g + "|"
	first, second := key, key+"m"
	if urban {
		first, second = second, first
	}
	if code := polishTERC[first]; code != "" {
		return code
	}
	return polishTERC[second]
}

// urePlain is a name in lower case with single spaces and a plain hyphen
// for URE's dash.
func urePlain(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(s, "–", "-")), " "))
}

// ureCity is the name of the city in "m. zabrze" or "m.st. warszawa".
func ureCity(s string) (string, bool) {
	for _, prefix := range []string{"m.st.", "m."} {
		if strings.HasPrefix(s, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(s, prefix)), true
		}
	}
	return "", false
}

// readXLSXRows reads the first sheet of a spreadsheet (xlsx) into its rows,
// each a cell's text by its column letter. Enough of the format for a plain
// table: shared and inline strings and numbers.
func readXLSXRows(file []byte) ([]map[string]string, error) {
	archive, err := zip.NewReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		return nil, err
	}
	var shared []string
	if part, err := readZipPart(archive, "xl/sharedStrings.xml"); err == nil {
		d := xml.NewDecoder(bytes.NewReader(part))
		var text strings.Builder
		inText, phonetic := false, 0
		for {
			tok, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "si":
					text.Reset()
				case "rPh":
					phonetic++
				case "t":
					inText = phonetic == 0
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "si":
					shared = append(shared, text.String())
				case "rPh":
					phonetic--
				case "t":
					inText = false
				}
			case xml.CharData:
				if inText {
					text.Write(t)
				}
			}
		}
	}
	part, err := readZipPart(archive, "xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	var rows []map[string]string
	d := xml.NewDecoder(bytes.NewReader(part))
	var row map[string]string
	var letter, kind string
	var value strings.Builder
	reading := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				row = map[string]string{}
			case "c":
				letter, kind = "", ""
				value.Reset()
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "r":
						letter = strings.TrimRight(a.Value, "0123456789")
					case "t":
						kind = a.Value
					}
				}
			case "v", "t":
				reading = true
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v", "t":
				reading = false
			case "c":
				if row == nil || letter == "" {
					continue
				}
				text := value.String()
				if kind == "s" {
					i, err := strconv.Atoi(strings.TrimSpace(text))
					if err != nil || i < 0 || i >= len(shared) {
						return nil, fmt.Errorf("cell in column %s: no shared string %q", letter, text)
					}
					text = shared[i]
				}
				row[letter] = text
			case "row":
				if row != nil {
					rows = append(rows, row)
				}
				row = nil
			}
		case xml.CharData:
			if reading {
				value.Write(t)
			}
		}
	}
	return rows, nil
}

// readZipPart reads one file of an archive, up to 64 MB.
func readZipPart(archive *zip.Reader, name string) ([]byte, error) {
	for _, f := range archive.File {
		if f.Name != name {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return io.ReadAll(io.LimitReader(r, 64<<20))
	}
	return nil, fmt.Errorf("no %s in the file", name)
}
