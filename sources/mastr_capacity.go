package sources

import (
	"archive/zip"
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Germany's installed solar capacity per municipality, from the
// Marktstammdatenregister of the Bundesnetzagentur (the register every
// generating unit in Germany must be entered in; licence "Datenlizenz
// Deutschland – Namensnennung – Version 2.0", dl-de/by-2-0, credit
// "Bundesnetzagentur, Marktstammdatenregister").
//
// The register has no table per municipality. Its public data is one archive
// a day (Gesamtdatenexport, about 3.4 GB, new at about 05:00): XML files of
// every unit, of which EinheitenSolar_*.xml (about 1.2 GB of the archive,
// 24 GB unpacked, five million units) hold the solar units with the
// municipality's key (Gemeindeschluessel, eight digits) on each. The fetcher
// reads only those files out of the archive, by byte range, and sums the
// units in operation (EinheitBetriebsstatus 35) per municipality. Nothing is
// written to disk. A fetch moves about 1.2 GB and takes some minutes: ask
// once a day at most.
//
// The capacity summed is the Nettonennleistung (kW): the lesser of a unit's
// panels and inverters, what it can feed into the grid. The register's
// Bruttoleistung (the panels, kWp), which the Bundesnetzagentur's own
// statistics count, is about a tenth more.
//
// No key. The download server now and then resets a connection: every range
// is asked for again a few times before the fetch gives up.

const mastrDownloadPage = "https://www.marktstammdatenregister.de/MaStR/Datendownload"

// mastrChunk is how much of the archive one request asks for.
const mastrChunk = 32 << 20

// mastrInOperation is the register's code for a unit in operation ("In Betrieb").
const mastrInOperation = "35"

// MaStRCapacityClient reads the register's daily export.
type MaStRCapacityClient struct {
	pageURL string
	client  *http.Client
	// tries is how many times one range is asked for; pause grows between them.
	tries int
	pause time.Duration
}

// NewMaStRCapacityClient creates the client.
func NewMaStRCapacityClient() *MaStRCapacityClient {
	return &MaStRCapacityClient{pageURL: mastrDownloadPage, client: &http.Client{Timeout: 10 * time.Minute},
		tries: 6, pause: 10 * time.Second}
}

// Fetch finds the day's export on the download page and sums its solar units.
func (s *MaStRCapacityClient) Fetch() ([]MunicipalCapacity, error) {
	page, err := s.page()
	if err != nil {
		return nil, err
	}
	link, asOf, err := ParseMaStRExportLink(page)
	if err != nil {
		return nil, err
	}
	archive := &rangeReader{url: link, client: s.client, tries: s.tries, pause: s.pause}
	if err := archive.stat(); err != nil {
		return nil, fmt.Errorf("%s: %w", link, err)
	}
	dir, err := zip.NewReader(archive, archive.size)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", link, err)
	}
	sums := map[string]*MaStRSum{}
	files := 0
	for _, f := range dir.File {
		if !strings.HasPrefix(f.Name, "EinheitenSolar_") || !strings.HasSuffix(f.Name, ".xml") {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		err = SumMaStRSolarUnits(r, sums)
		r.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		files++
	}
	if files == 0 || len(sums) == 0 {
		return nil, fmt.Errorf("%s: no solar units found (%d files of EinheitenSolar)", link, files)
	}
	return MaStRCapacity(sums, asOf), nil
}

func (s *MaStRCapacityClient) page() ([]byte, error) {
	resp, err := s.client.Get(s.pageURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from the download page", resp.StatusCode)
	}
	return body, nil
}

// The day's export, not the quarterly ones (those are under /Stichtag/).
var mastrExportLink = regexp.MustCompile(`https://download\.marktstammdatenregister\.de/Gesamtdatenexport_(\d{8})_[0-9.]+\.zip`)

// ParseMaStRExportLink finds the address of the day's export on the download
// page, and the day in its name: the day the figures are for.
func ParseMaStRExportLink(page []byte) (link string, asOf time.Time, err error) {
	m := mastrExportLink.FindSubmatch(page)
	if m == nil {
		return "", time.Time{}, fmt.Errorf("no Gesamtdatenexport link on the download page")
	}
	asOf, err = time.Parse("20060102", string(m[1]))
	if err != nil {
		return "", time.Time{}, err
	}
	return string(m[0]), asOf, nil
}

// MaStRSum is what one municipality's units in operation add up to.
type MaStRSum struct {
	KW    float64
	Units int
}

var (
	mastrUnitEnd  = []byte("</EinheitSolar>")
	mastrKey      = []byte("<Gemeindeschluessel>")
	mastrStatus   = []byte("<EinheitBetriebsstatus>")
	mastrCapacity = []byte("<Nettonennleistung>")
)

// SumMaStRSolarUnits reads one EinheitenSolar file (XML in UTF-16, one
// <EinheitSolar> per unit, its fields as flat elements) and adds every unit
// in operation to its municipality's sum. A unit without a municipality key
// of eight digits or without a capacity is left out.
//
// The file is not read with encoding/xml: five million units take it many
// minutes. The three fields wanted are digits and dots, so every character
// beyond ASCII is read as "?" and the elements are found as bytes.
func SumMaStRSolarUnits(r io.Reader, sums map[string]*MaStRSum) error {
	in := bufio.NewReaderSize(r, 1<<20)
	bigEndian := false
	if bom, err := in.Peek(2); err == nil {
		switch {
		case bom[0] == 0xFF && bom[1] == 0xFE:
			in.Discard(2)
		case bom[0] == 0xFE && bom[1] == 0xFF:
			bigEndian = true
			in.Discard(2)
		}
	}
	raw := make([]byte, 1<<20)
	var text []byte // what is read and not yet a whole unit
	odd := 0        // 1 when raw[0] is the first half of a character
	seen := false
	for {
		n, err := in.Read(raw[odd:])
		n += odd
		for i := 0; i+1 < n; i += 2 {
			lo, hi := raw[i], raw[i+1]
			if bigEndian {
				lo, hi = hi, lo
			}
			if hi != 0 || lo >= 0x80 {
				lo = '?'
			}
			text = append(text, lo)
		}
		odd = n % 2
		if odd == 1 {
			raw[0] = raw[n-1]
		}
		done := 0
		for {
			end := bytes.Index(text[done:], mastrUnitEnd)
			if end < 0 {
				break
			}
			addMaStRUnit(text[done:done+end], sums)
			seen = true
			done += end + len(mastrUnitEnd)
		}
		text = append(text[:0], text[done:]...)
		if len(text) > 4<<20 {
			return fmt.Errorf("no end of a unit in 4 MB: not an EinheitenSolar file")
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if !seen {
		return fmt.Errorf("no unit in the file")
	}
	return nil
}

func addMaStRUnit(unit []byte, sums map[string]*MaStRSum) {
	if string(mastrField(unit, mastrStatus)) != mastrInOperation {
		return
	}
	key := mastrField(unit, mastrKey)
	if len(key) != 8 {
		return
	}
	for _, d := range key {
		if d < '0' || d > '9' {
			return
		}
	}
	kw, err := strconv.ParseFloat(string(mastrField(unit, mastrCapacity)), 64)
	if err != nil || kw < 0 {
		return
	}
	sum := sums[string(key)]
	if sum == nil {
		sum = &MaStRSum{}
		sums[string(key)] = sum
	}
	sum.KW += kw
	sum.Units++
}

// mastrField gives the text of the element that starts with open ("<Name>").
func mastrField(unit, open []byte) []byte {
	at := bytes.Index(unit, open)
	if at < 0 {
		return nil
	}
	rest := unit[at+len(open):]
	end := bytes.IndexByte(rest, '<')
	if end < 0 {
		return nil
	}
	return bytes.TrimSpace(rest[:end])
}

// MaStRCapacity turns the sums into the municipalities' figures, by key.
func MaStRCapacity(sums map[string]*MaStRSum, asOf time.Time) []MunicipalCapacity {
	out := make([]MunicipalCapacity, 0, len(sums))
	for key, sum := range sums {
		out = append(out, MunicipalCapacity{Country: "DE", Municipality: key, Kind: "solar",
			MW: sum.KW / 1000, Units: sum.Units, AsOf: asOf})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Municipality < out[j].Municipality })
	return out
}

// rangeReader reads a file on a web server by byte range (io.ReaderAt), one
// chunk ahead: what follows a read is in memory for the next one, so a file
// read from start to end costs one request per chunk.
type rangeReader struct {
	url    string
	client *http.Client
	tries  int
	pause  time.Duration

	size  int64
	start int64 // where chunk is in the file
	chunk []byte
}

// stat asks for the file's size and checks the server gives ranges.
func (r *rangeReader) stat() error {
	resp, err := r.client.Head(r.url)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength <= 0 || resp.Header.Get("Accept-Ranges") != "bytes" {
		return fmt.Errorf("the server gives no size or no byte ranges")
	}
	r.size = resp.ContentLength
	return nil
}

func (r *rangeReader) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) {
		at := off + int64(n)
		if at >= r.size {
			return n, io.EOF
		}
		if at < r.start || at >= r.start+int64(len(r.chunk)) {
			if err := r.load(at); err != nil {
				return n, err
			}
		}
		n += copy(p[n:], r.chunk[at-r.start:])
	}
	return n, nil
}

// load fetches the chunk that starts at off, trying again after a failure.
func (r *rangeReader) load(off int64) error {
	end := min(off+mastrChunk, r.size) - 1
	var err error
	for try := 0; try < max(r.tries, 1); try++ {
		if try > 0 {
			time.Sleep(time.Duration(try) * r.pause)
		}
		var body []byte
		if body, err = r.get(off, end); err == nil {
			r.start, r.chunk = off, body
			return nil
		}
	}
	return fmt.Errorf("bytes %d-%d: %w", off, end, err)
}

func (r *rangeReader) get(off, end int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, r.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, end))
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, end-off+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) != end-off+1 {
		return nil, fmt.Errorf("got %d bytes of %d", len(body), end-off+1)
	}
	return body, nil
}
