package main

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	maxBases = 6 // a word with more is a pronoun or a table read wrongly: its bases only add noise
)

// Language says what a list is made of.
type Language struct {
	Tag       string   `json:"tag"`
	Name      string   `json:"name"`
	Sources   []string `json:"sources"`
	Scripts   []string `json:"scripts"`
	Frequency string   `json:"frequency"`
}

// Manifest names every file of a release. Its SHA-384 names the release.
type Manifest struct {
	Format  int            `json:"format"`
	Fold    int            `json:"fold"` // the version of the folding rule: a reader folds words by the same one
	Detect  File           `json:"detect"`
	Lists   []ListFile     `json:"lists"`
	Sources []ManifestFrom `json:"sources"`
}

// File is a file of the release.
type File struct {
	Name    string   `json:"name"`
	SHA256  string   `json:"sha256"`
	Bytes   int      `json:"bytes"`
	Licence string   `json:"licence"` // SPDX, of this file
	Sources []string `json:"sources"` // ids below
	Changes string   `json:"changes"` // what we did with them, as the licences ask
}

// ListFile is the list of one language.
type ListFile struct {
	Language string `json:"language"`
	Title    string `json:"title"`
	File
	Forms int `json:"forms"` // words the list knows
	Pairs int `json:"pairs"` // word and base word
	Bases int `json:"bases"`
	Own   int `json:"own"` // pairs of our own list
	// Common is the share of the 5,000 most common words that the list knows. A language needs 80 % to be in a release.
	Common string `json:"common"`
}

// ManifestFrom is a source as it is named in a release.
type ManifestFrom struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	URL         string `json:"url"`
	SHA256      string `json:"sha256"`
	Licence     string `json:"licence"`
	LicenceURL  string `json:"licence_url"`
	Attribution string `json:"attribution"`
}

// letters that Unicode does not decompose into a letter and an accent
var foldMore = strings.NewReplacer("ß", "ss", "ø", "o", "æ", "ae", "œ", "oe", "ł", "l", "đ", "d", "ð", "d", "þ", "th", "ı", "i", "ς", "σ")

const foldVersion = 1

// fold is the rule of the words library, version 1; testdata/fold.tsv holds both to the same answers.
func fold(s string) string {
	var b strings.Builder
	var last rune
	for _, r := range norm.NFKD.String(strings.ToLower(s)) {
		if !unicode.Is(unicode.Mn, r) || r == '\u0306' && last == 'и' {
			b.WriteRune(r)
		}
		last = r
	}
	return foldMore.Replace(norm.NFC.String(b.String()))
}

func lines(id string, f func(a, b string)) error {
	r, err := os.Open(pairsFile(id))
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	z, err := gzip.NewReader(bufio.NewReaderSize(r, 1<<20))
	if err != nil {
		return err
	}
	h := sha256.New()
	s := bufio.NewScanner(io.TeeReader(z, h))
	for s.Scan() {
		a, b, ok := strings.Cut(s.Text(), "\t")
		if !ok {
			return fmt.Errorf("%s: a line without a tab", id)
		}
		f(a, b)
	}
	if s.Err() != nil {
		return s.Err()
	}
	for _, x := range allSources {
		if x.ID == id && x.PairsSHA256 != hex.EncodeToString(h.Sum(nil)) {
			return fmt.Errorf("pairs/%s.tsv.gz is not the one sources.json names", id)
		}
	}
	return nil
}

var allSources []Source

// inScripts reports whether every letter of s is of one of the scripts.
func inScripts(s string, scripts []string) bool {
	for _, n := range scripts {
		t := unicode.Scripts[n]
		if !strings.ContainsFunc(s, func(r rune) bool { return !unicode.Is(t, r) }) {
			return true
		}
	}
	return false
}

// value writes how to come from a form to its base: bytes to drop in front, bytes to drop at the end, text to put there.
func value(form, base string) []byte {
	best, front, back := base, 0, len(form)
	for f := 0; f < len(form) && f <= 4; f++ {
		c := 0
		for c < len(form)-f && c < len(base) && form[f+c] == base[c] {
			c++
		}
		if add := base[c:]; len(add) < len(best) {
			best, front, back = add, f, len(form)-f-c
		}
	}
	return append([]byte{byte(front), byte(back)}, best...)
}

func buildList(l Language) ([]byte, ListFile, error) {
	out := ListFile{Language: l.Tag, Title: l.Name}
	plain := func(s string) bool { return s != "" && inScripts(s, l.Scripts) && utf8.RuneCountInString(s) <= 40 }
	var all []string // "form\x00base", folded
	add := func(form, base string) {
		if form, base = fold(form), fold(base); plain(form) && plain(base) && (form == base || utf8.RuneCountInString(form) > 1) {
			all = append(all, form+"\x00"+base)
		}
	}
	for _, id := range l.Sources {
		if err := lines(id, add); err != nil {
			return nil, out, err
		}
	}
	remove := map[string]bool{}
	if b, err := os.ReadFile(filepath.Join("own", l.Tag+".tsv")); err == nil {
		for line := range strings.Lines(string(b)) {
			line = strings.TrimSpace(line)
			if line == "" || line[0] == '#' {
				continue
			}
			f, base, ok := strings.Cut(strings.TrimPrefix(line, "-"), "\t")
			if !ok || !plain(fold(f)) || !plain(fold(base)) {
				return nil, out, fmt.Errorf("own/%s.tsv: %q is not a form, a tab and a base", l.Tag, line)
			}
			if line[0] == '-' {
				remove[fold(f)+"\x00"+fold(base)] = true
				continue
			}
			add(f, base)
			out.Own++
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, out, err
	}
	slices.Sort(all)
	all = slices.Compact(all)
	all = slices.DeleteFunc(all, func(k string) bool { return remove[k] })

	find := func(form string) []string { // the pairs of one form
		i, _ := slices.BinarySearch(all, form+"\x00")
		j := i
		for j < len(all) && strings.HasPrefix(all[j], form) && all[j][len(form)] == 0 {
			j++
		}
		return all[i:j]
	}
	// A base that is itself only a form ("gekochte" of "gekocht" of "kopen") gives way to its own bases.
	var resolve func(base string, depth int) []string
	resolve = func(base string, depth int) []string {
		ps := find(base)
		if len(ps) == 0 || depth == 3 {
			return []string{base}
		}
		if _, self := slices.BinarySearch(ps, base+"\x00"+base); self {
			return []string{base}
		}
		var o []string
		for _, p := range ps {
			o = append(o, resolve(p[len(base)+1:], depth+1)...)
		}
		return o
	}
	memo := map[string][]string{}
	bases := map[string]struct{}{}
	keys := make([]string, 0, len(all))
	emit := func(form string, bs []string) {
		slices.Sort(bs)
		bs = slices.Compact(bs)
		if len(bs) > maxBases {
			if !slices.Contains(bs, form) {
				return
			}
			bs = []string{form} // "avoir" is itself, whatever tables name it
		}
		for _, b := range bs {
			bases[b] = struct{}{}
			keys = append(keys, form+"\x00"+b)
		}
	}
	for i := 0; i < len(all); {
		form, _, _ := strings.Cut(all[i], "\x00")
		j := i
		var bs []string
		for ; j < len(all) && strings.HasPrefix(all[j], form) && all[j][len(form)] == 0; j++ {
			b := all[j][len(form)+1:]
			r, ok := memo[b]
			if !ok {
				r = resolve(b, 0)
				memo[b] = r
			}
			bs = append(bs, r...)
		}
		emit(form, bs)
		i = j
	}
	clear(memo)
	all = nil
	// every base is known as a word of its own, also one that was dropped above
	slices.Sort(keys)
	done := keys
	for b := range bases {
		if i, _ := slices.BinarySearch(done, b+"\x00"); i == len(done) || !strings.HasPrefix(done[i], b+"\x00") {
			keys = append(keys, b+"\x00"+b)
		}
	}
	slices.Sort(keys)
	a := newAutomaton()
	last := ""
	var group [][]byte
	flush := func() error {
		slices.SortFunc(group, bytes.Compare)
		for _, k := range group {
			if err := a.add(k); err != nil {
				return err
			}
		}
		group = group[:0]
		return nil
	}
	for _, k := range keys {
		form, base, _ := strings.Cut(k, "\x00")
		if form != last {
			if err := flush(); err != nil {
				return nil, out, err
			}
			last = form
			out.Forms++
		}
		group = append(group, append([]byte(form+"\x00"), value(form, base)...))
	}
	if err := flush(); err != nil {
		return nil, out, err
	}
	out.Pairs, out.Bases = len(keys), len(bases)
	b, err := a.bytes()
	if err != nil {
		return nil, out, err
	}
	// read it back: the file must say what went in
	n := 0
	err = walk(b, func([]byte) error { n++; return nil })
	if err == nil && n != len(keys) {
		err = fmt.Errorf("%d keys went in and %d came out", len(keys), n)
	}
	return b, out, err
}

// weakest gives the licence of a file that is made of sources under these licences.
func weakest(ls []string) (string, error) {
	o := "CC-BY-4.0"
	for _, l := range ls {
		switch l {
		case "CC-BY-SA-4.0", "CC-BY-SA-3.0": // 3.0 allows a changed work under a later version (its section 4b)
			o = "CC-BY-SA-4.0"
		case "CC-BY-4.0":
		default:
			return "", fmt.Errorf("the licence %s is not one we know how to pass on", l)
		}
	}
	return o, nil
}

var showMissing = flag.Int("missing", 0, "how many of the common words that a list does not know to print")

// coverage gives the share of the 5,000 most common words that a list knows, and the others.
func coverage(l Language, list []byte) (float64, []string, error) {
	count := map[string]int{}
	var bad error
	if err := lines(l.Frequency, func(w, c string) {
		n, err := strconv.Atoi(c)
		if err != nil {
			bad = err
		}
		count[fold(w)] += n
	}); err != nil || bad != nil {
		return 0, nil, cmp.Or(err, bad)
	}
	var ws []string
	for w := range count {
		ws = append(ws, w)
	}
	slices.SortFunc(ws, func(a, b string) int { return cmp.Or(count[b]-count[a], strings.Compare(a, b)) })
	ws = ws[:min(5000, len(ws))]
	missing := slices.DeleteFunc(slices.Clone(ws), func(w string) bool { return knows(list, w) })
	return 100 * float64(len(ws)-len(missing)) / float64(len(ws)), missing, nil
}

func build(ss []Source, pick func(string) bool, dir string, accept bool) error {
	allSources = ss
	b, err := os.ReadFile("languages.json")
	if err != nil {
		return err
	}
	var ls []Language
	if err = json.Unmarshal(b, &ls); err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	used := map[string]bool{}
	file := func(name string, b []byte, from []string, changes string) (File, error) {
		f := File{Name: name, SHA256: sum256(b), Bytes: len(b), Sources: from, Changes: changes}
		var lic []string
		for _, s := range ss {
			if slices.Contains(from, s.ID) {
				used[s.ID] = true
				lic = append(lic, s.Licence)
			}
		}
		if len(lic) != len(from) {
			return f, fmt.Errorf("%s: a source is not in sources.json", name)
		}
		var err error
		if f.Licence, err = weakest(lic); err != nil {
			return f, err
		}
		return f, os.WriteFile(filepath.Join(dir, name), b, 0o644)
	}
	m := Manifest{Format: 1, Fold: foldVersion}
	for _, l := range ls {
		if !pick(l.Tag) {
			continue
		}
		b, f, err := buildList(l)
		if err != nil {
			return fmt.Errorf("%s: %w", l.Tag, err)
		}
		if f.File, err = file(l.Tag+".awl", b, l.Sources, "word forms and base words taken out, folded, filtered and packed; our own pairs added"); err != nil {
			return err
		}
		share, missing, err := coverage(l, b)
		if err != nil {
			return err
		}
		f.Common = fmt.Sprintf("%.1f%%", share)
		m.Lists = append(m.Lists, f)
		fmt.Printf("%s: %d words, %d pairs, %d bases, %d own, %.2f MB, knows %s of the common words; not %s\n", l.Tag, f.Forms, f.Pairs, f.Bases, f.Own, float64(len(b))/1e6, f.Common, strings.Join(missing[:min(len(missing), *showMissing)], " "))
	}
	lists, err := readLists(dir, ls)
	if err != nil {
		return err
	}
	b, from, err := buildDetect(ls, lists)
	if err != nil {
		return err
	}
	if m.Detect, err = file("detect.awl", b, from, "counts of words turned into probabilities of words and of three letters in a row, rounded and packed"); err != nil {
		return err
	}
	fmt.Printf("detect: %.2f MB\n", float64(len(b))/1e6)
	for _, s := range ss {
		if used[s.ID] {
			m.Sources = append(m.Sources, ManifestFrom{s.ID, s.Version, s.URL, s.SHA256, s.Licence, s.LicenceURL, s.Attribution})
		}
	}
	var o bytes.Buffer
	e := json.NewEncoder(&o)
	e.SetEscapeHTML(false)
	e.SetIndent("", " ")
	if err = e.Encode(m); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), o.Bytes(), 0o644); err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Join(dir, "LICENSES"), 0o755); err != nil {
		return err
	}
	for _, n := range []string{"CC-BY-SA-4.0.txt", "CC-BY-SA-3.0.txt", "CC-BY-4.0.txt"} {
		t, err := os.ReadFile(filepath.Join("LICENSES", n))
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, "LICENSES", n), t, 0o644)
		}
		if err != nil {
			return err
		}
	}
	got := fmt.Sprintf("%x\n", sha512.Sum384(o.Bytes()))
	fmt.Print("release ", got)
	if accept {
		return os.WriteFile("RELEASE", []byte(got), 0o644)
	}
	want, err := os.ReadFile("RELEASE")
	if err != nil {
		return err
	}
	if string(want) != got {
		return fmt.Errorf("RELEASE says %s: look at what changed, and build with -accept", strings.TrimSpace(string(want)))
	}
	return nil
}

func sum256(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// verify checks a release against RELEASE: every digest, and that every file reads.
func verify(dir string) error {
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return err
	}
	want, err := os.ReadFile("RELEASE")
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x\n", sha512.Sum384(b)) != string(want) {
		return fmt.Errorf("the manifest is not the one that RELEASE names")
	}
	var m Manifest
	if err = json.Unmarshal(b, &m); err != nil {
		return err
	}
	files := []ListFile{{File: m.Detect}}
	for _, f := range append(files, m.Lists...) {
		b, err := os.ReadFile(filepath.Join(dir, f.Name))
		if err != nil {
			return err
		}
		if sum256(b) != f.SHA256 {
			return fmt.Errorf("%s has another SHA-256 than its manifest says", f.Name)
		}
		n, wrong := 0, 0
		if err = walk(b, func(k []byte) error {
			n++
			if f.Language != "" {
				form, v, ok := bytes.Cut(k, []byte{0})
				if !ok || len(v) < 2 || int(v[0])+int(v[1]) > len(form) || !knows(b, string(form[v[0]:len(form)-int(v[1])])+string(v[2:])) {
					wrong++
				}
			}
			return nil
		}); err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
		if wrong > 0 || f.Language != "" && n != f.Pairs {
			return fmt.Errorf("%s: %d pairs, %d of them wrong; the manifest says %d", f.Name, n, wrong, f.Pairs)
		}
		fmt.Println("ok", f.Name, n)
	}
	return nil
}

// dump writes a list as text.
func dump(file string, out io.Writer) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	err = walk(b, func(k []byte) error {
		form, v, _ := bytes.Cut(k, []byte{0})
		_, err := fmt.Fprintf(w, "%s\t%s%s\n", form, form[v[0]:len(form)-int(v[1])], v[2:])
		return err
	})
	return errors.Join(err, w.Flush())
}
