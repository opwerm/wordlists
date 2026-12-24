package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// pairs is a set of lines "form\tbase", as the source writes them. A pair of a word with itself says: this is a base word.
type pairs map[string]struct{}

func (p pairs) add(form, base string) {
	if form, base = strings.TrimSpace(form), strings.TrimSpace(base); word(form) && word(base) {
		p[form+"\t"+base] = struct{}{}
	}
}

// word reports whether s is one plain word: letters and their marks, nothing else.
func word(s string) bool {
	if s == "" || utf8.RuneCountInString(s) > 40 {
		return false
	}
	for i, r := range s {
		if !unicode.IsLetter(r) && (i == 0 || !unicode.Is(unicode.Mn, r)) {
			return false
		}
	}
	return true
}

func set(s ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range s {
		m[x] = true
	}
	return m
}

var (
	noPOS = set("character", "symbol", "phrase", "proverb", "prefix", "suffix", "infix", "interfix", "punct", "circumfix", "letter", "abbrev")
	// forms that are not forms: table headings, scripts, words of another kind, spellings nobody should be led to
	noTag = set("table-tags", "inflection-template", "class", "romanization", "auxiliary", "pronoun", "obsolete", "archaic", "misspelling",
		"nonstandard", "proscribed", "abbreviation", "initialism", "acronym", "clipping", "contraction", "pronunciation-spelling", "Internet",
		"eye-dialect", "plural-of", "singular-of", "demonym", "surname", "uppercase", "lowercase", "error-unrecognized-form", "augmentative", "childish", "humorous")
	// words whose tables list their neighbours (I, me, mine; van, daarvan): only a page that says "form of" counts
	closed = set("pron", "prep", "postp", "conj", "article", "particle", "intj", "contraction", "num")
	// tags that name another word when they stand alone
	notAlone = set("feminine", "masculine", "neuter", "perfective", "imperfective", "adjective", "adverb", "relational", "abstract-noun", "collective", "noun", "verb")
	// where a spelling is at home: with these alone, "alternative" is a spelling of today, such as colour and color
	place = set("alternative", "UK", "US", "British", "American", "Commonwealth", "Canada", "Australia", "Ireland", "Netherlands", "Belgium", "Germany", "Austria", "Switzerland", "Brazil", "Portugal")
)

type entry struct {
	Word  string `json:"word"`
	POS   string `json:"pos"`
	Forms []struct {
		Form string   `json:"form"`
		Tags []string `json:"tags"`
	} `json:"forms"`
	Senses []struct {
		Tags   []string `json:"tags"`
		FormOf []struct {
			Word string `json:"word"`
		} `json:"form_of"`
		AltOf []struct {
			Word string `json:"word"`
		} `json:"alt_of"`
	} `json:"senses"`
}

func has(tags []string, m map[string]bool) bool {
	return slices.ContainsFunc(tags, func(t string) bool { return m[t] })
}

func only(tags []string, m map[string]bool) bool {
	return len(tags) > 0 && !slices.ContainsFunc(tags, func(t string) bool { return !m[t] })
}

func wiktextract(s Source, r io.Reader, p pairs) error {
	b := bufio.NewReaderSize(r, 1<<20)
	diminutives := s.ID == "wiktionary-nl" // a Dutch diminutive is an everyday form: huisje, kopje
	for {
		line, err := b.ReadBytes('\n')
		if errors.Is(err, io.EOF) && len(line) == 0 {
			return nil
		} else if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		var e entry
		if err := json.Unmarshal(line, &e); err != nil {
			return err
		}
		if noPOS[e.POS] || !word(e.Word) {
			continue
		}
		own := false // it has a meaning that is not "form of another word"
		for _, x := range e.Senses {
			old := has(x.Tags, noTag)
			if len(x.FormOf) == 0 && len(x.AltOf) == 0 && !old {
				own = true
			}
			if !old {
				for _, f := range x.FormOf {
					if closed[e.POS] && slices.Contains(x.Tags, "reflexive") {
						continue
					}
					p.add(e.Word, f.Word)
				}
			}
		}
		if !own {
			continue
		}
		p.add(e.Word, e.Word)
		if closed[e.POS] {
			continue
		}
		for _, f := range e.Forms {
			switch {
			case has(f.Tags, noTag), only(f.Tags, notAlone):
			case slices.Contains(f.Tags, "diminutive") && !diminutives:
			case slices.Contains(f.Tags, "alternative"):
				// a short alternative is most often another word: que is no barbecue
				if only(f.Tags, place) && len(f.Form) > 4 && len(e.Word) > 4 && f.Form[0] == e.Word[0] {
					p.add(f.Form, e.Word)
				}
			default:
				p.add(f.Form, e.Word)
			}
		}
	}
}

// pymorphy reads the dictionary of OpenCorpora as pymorphy packs it: a dawgdic of "word \x01 base64(paradigm, index)".
func pymorphy(_ Source, r io.Reader, p pairs) error {
	z, err := unzip(r)
	if err != nil {
		return err
	}
	read := func(name string) []byte {
		if err != nil {
			return nil
		}
		var f io.ReadCloser
		if f, err = z.Open("pymorphy3_dicts_ru/data/" + name); err != nil {
			return nil
		}
		defer func() { _ = f.Close() }()
		var b []byte
		b, err = io.ReadAll(f)
		return b
	}
	var suffixes []string
	sj, pa, dw := read("suffixes.json"), read("paradigms.array"), read("words.dawg")
	if err != nil {
		return err
	}
	if err = json.Unmarshal(sj, &suffixes); err != nil {
		return err
	}
	prefixes := []string{"", "по", "наи"} // paradigm_prefixes of its meta.json
	le := binary.LittleEndian
	paradigms := make([][]uint16, le.Uint16(pa))
	pa = pa[2:]
	for i := range paradigms {
		n := int(le.Uint16(pa))
		pa = pa[2:]
		for j := range n {
			paradigms[i] = append(paradigms[i], le.Uint16(pa[2*j:]))
		}
		pa = pa[2*n:]
	}
	n := int(le.Uint32(dw))
	units, guide := dw[4:4+4*n], dw[4+4*n+4:]
	unit := func(i uint32) uint32 { return le.Uint32(units[4*i:]) }
	var walk func(i uint32, key []byte) error
	walk = func(i uint32, key []byte) error {
		u := unit(i)
		off := (u >> 10) << ((u & (1 << 9)) >> 6)
		if u&(1<<8) != 0 {
			w, v, ok := bytes.Cut(key, []byte{1})
			d, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(v)))
			if !ok || err != nil || len(d) != 4 {
				return fmt.Errorf("a key of words.dawg does not read: %q", key)
			}
			para, at := paradigms[binary.BigEndian.Uint16(d)], int(binary.BigEndian.Uint16(d[2:]))
			k := len(para) / 3
			stem := strings.TrimSuffix(strings.TrimPrefix(string(w), prefixes[para[2*k+at]]), suffixes[para[at]])
			p.add(string(w), prefixes[para[2*k]]+stem+suffixes[para[0]])
		}
		for c := guide[2*i]; c != 0; {
			next := i ^ off ^ uint32(c)
			if unit(next)&(1<<31|0xff) != uint32(c) {
				return errors.New("words.dawg is broken")
			}
			if err := walk(next, append(key, c)); err != nil {
				return err
			}
			c = guide[2*next+1]
		}
		return nil
	}
	return walk(0, nil)
}

func unzip(r io.Reader) (*zip.Reader, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return zip.NewReader(bytes.NewReader(b), int64(len(b)))
}

func sloleks(_ Source, r io.Reader, p pairs) error {
	z, err := unzip(r)
	if err != nil {
		return err
	}
	// <lemma> is before the word forms of its entry, and each <orthography> has one <form>
	text := func(l string) string {
		l = l[strings.IndexByte(l, '>')+1:]
		l, _, _ = strings.Cut(l, "<")
		return html.UnescapeString(l)
	}
	for _, f := range z.File {
		if !strings.HasSuffix(f.Name, ".xml") {
			continue
		}
		o, err := f.Open()
		if err != nil {
			return err
		}
		lemma, spelling := "", false
		s := bufio.NewScanner(o)
		s.Buffer(nil, 1<<24)
		for s.Scan() {
			switch l := strings.TrimSpace(s.Text()); {
			case strings.HasPrefix(l, "<lemma"):
				lemma = text(l)
				p.add(lemma, lemma)
			case strings.HasPrefix(l, "<orthography") && !strings.HasPrefix(l, "<orthographyList"):
				spelling = true
			case spelling && strings.HasPrefix(l, "<form>"):
				p.add(text(l), lemma)
				spelling = false
			}
		}
		if err = errors.Join(s.Err(), o.Close()); err != nil {
			return err
		}
	}
	return nil
}

func ordbank(_ Source, r io.Reader, p pairs) error {
	// the file is a .tar.gz inside our own gzip
	z, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	files := map[string][]string{}
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return err
		}
		if n := filepath.Base(h.Name); n == "fullformsliste.txt" || n == "lemma.txt" {
			b, err := io.ReadAll(t)
			if err != nil {
				return err
			}
			if !utf8.Valid(b) { // Latin-1
				u := make([]rune, len(b))
				for i, c := range b {
					u[i] = rune(c)
				}
				b = []byte(string(u))
			}
			files[n] = strings.Split(string(b), "\n")
		}
	}
	lemma := map[string]string{}
	for _, l := range files["lemma.txt"][1:] { // LOEPENR, LEMMA_ID, GRUNNFORM
		if f := strings.Split(strings.TrimSuffix(l, "\r"), "\t"); len(f) > 2 {
			lemma[f[1]] = f[2]
			p.add(f[2], f[2])
		}
	}
	for _, l := range files["fullformsliste.txt"][1:] { // LOEPENR, LEMMA_ID, OPPSLAG
		if f := strings.Split(strings.TrimSuffix(l, "\r"), "\t"); len(f) > 3 {
			p.add(f[2], lemma[f[1]])
		}
	}
	return nil
}

var plainNumber = regexp.MustCompile(`^[0-9]+$`)

// frequency keeps the words and their counts: "word\tcount".
func frequency(_ Source, r io.Reader, p pairs) error {
	s := bufio.NewScanner(r)
	for s.Scan() {
		if w, n, ok := strings.Cut(s.Text(), " "); ok && plainNumber.MatchString(n) && word(w) {
			p[w+"\t"+n] = struct{}{}
		}
	}
	return s.Err()
}

func pairsFile(id string) string { return filepath.Join("pairs", id+".tsv.gz") }

func extract(ss []Source, pick func(string) bool, pin bool) error {
	readers := map[string]func(Source, io.Reader, pairs) error{"wiktextract": wiktextract, "pymorphy": pymorphy, "sloleks": sloleks, "ordbank": ordbank, "frequency": frequency}
	if err := os.MkdirAll("pairs", 0o755); err != nil {
		return err
	}
	for i := range ss {
		s := &ss[i]
		if !pick(s.ID) {
			continue
		}
		r, err := open(*s)
		if err != nil {
			return err
		}
		h := sha256.New()
		t := io.TeeReader(r, h)
		p := pairs{}
		if err = readers[s.Kind](*s, t, p); err == nil {
			_, err = io.Copy(io.Discard, t)
		}
		if err = errors.Join(err, r.Close()); err != nil {
			return fmt.Errorf("%s: %w", s.ID, err)
		}
		if got := hex.EncodeToString(h.Sum(nil)); got != s.SHA256 {
			return fmt.Errorf("%s: cache/%s holds another file (%s)", s.ID, s.ID, got)
		}
		lines := make([]string, 0, len(p))
		for l := range p {
			lines = append(lines, l)
		}
		clear(p)
		slices.Sort(lines)
		f, err := os.Create(pairsFile(s.ID))
		if err != nil {
			return err
		}
		z := gzip.NewWriter(f)
		h.Reset()
		w := bufio.NewWriterSize(io.MultiWriter(z, h), 1<<20)
		for _, l := range lines {
			_, _ = w.WriteString(l)
			_ = w.WriteByte('\n')
		}
		if err = errors.Join(w.Flush(), z.Close(), f.Close()); err != nil {
			return err
		}
		sum := hex.EncodeToString(h.Sum(nil))
		if pin {
			s.PairsSHA256 = sum
			if err = writeSources(ss); err != nil {
				return err
			}
		} else if s.PairsSHA256 != sum {
			return fmt.Errorf("%s: its pairs have the SHA-256 %s, and sources.json says %q", s.ID, sum, s.PairsSHA256)
		}
		fmt.Println("extracted", s.ID, len(lines), sum)
	}
	return nil
}
