package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestAutomatonKeepsEveryKey(t *testing.T) {
	keys := []string{"a", "ab\x00\x00\x01", "ab\x00\x00\x02x", "abc", "b", "bab\x00\x00\x01", "\xff\xfe"}
	a := newAutomaton()
	for _, k := range keys {
		if err := a.add([]byte(k)); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range []string{"", "a", "\xff\xfe"} {
		if a.add([]byte(k)) == nil {
			t.Errorf("%q was taken out of order", k)
		}
	}
	b, err := a.bytes()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	if err = walk(b, func(k []byte) error { got = append(got, string(k)); return nil }); err != nil || !slices.Equal(got, keys) {
		t.Fatalf("%q, %v", got, err)
	}
	if !knows(b, "ab") || !knows(b, "bab") || knows(b, "a") || knows(b, "abc") || knows(b, "ba") {
		t.Error("knows is wrong")
	}
	if walk(b[:len(b)-4], nil) == nil || walk([]byte("something else that is long"), nil) == nil {
		t.Error("a broken file was read")
	}
}

func TestValue(t *testing.T) {
	for _, c := range []struct {
		form, base string
		want       []byte
	}{
		{"kopen", "kopen", []byte{0, 0}},
		{"huizen", "huis", []byte("\x00\x03s")},
		{"gemaakt", "maken", []byte("\x02\x03ken")},
		{"went", "go", []byte("\x00\x04go")},
	} {
		if got := value(c.form, c.base); !bytes.Equal(got, c.want) {
			t.Errorf("%s of %s: %q", c.form, c.base, got)
		}
	}
}

func TestWord(t *testing.T) {
	for _, w := range []string{"kind", "де́ти", "é", "ΟΔΟΣ"} {
		if !word(w) {
			t.Errorf("%q is a word", w)
		}
	}
	for _, w := range []string{"", "a b", "don't", "co-op", "h2o", "\u0301a", strings.Repeat("a", 41)} {
		if word(w) {
			t.Errorf("%q is no word", w)
		}
	}
}

// The folding rule has a second copy in the words library: both are held to one file.
func TestFold(t *testing.T) {
	f, err := os.Open("testdata/fold.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	n := 0
	for s := bufio.NewScanner(f); s.Scan(); {
		in, want, ok := strings.Cut(s.Text(), "\t")
		if !ok || in[0] == '#' {
			continue
		}
		n++
		if got := fold(in); got != want {
			t.Errorf("%q folds to %q, not %q", in, got, want)
		}
		if fold(want) != want {
			t.Errorf("%q changes when it is folded again", want)
		}
	}
	if n < 20 {
		t.Fatalf("only %d lines", n)
	}
}

func TestLicences(t *testing.T) {
	if l, err := weakest([]string{"CC-BY-SA-3.0", "CC-BY-SA-4.0"}); l != "CC-BY-SA-4.0" || err != nil {
		t.Error(l, err)
	}
	if _, err := weakest([]string{"GPL-3.0-only"}); err == nil {
		t.Error("a licence nobody looked at was passed on")
	}
}

// The small release is what the tests of the words library read, too. Built twice, it is the same to the byte, and the one that RELEASE names.
func TestSmallRelease(t *testing.T) {
	out := []string{t.TempDir(), t.TempDir()}
	t.Chdir("testdata/small")
	ss, err := readSources()
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range out {
		if err = build(ss, func(string) bool { return true }, dir, false); err != nil {
			t.Fatal(err)
		}
		if err = verify(dir); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"manifest.json", "en.awl", "nl.awl", "ru.awl", "detect.awl"} {
		a, _ := os.ReadFile(out[0] + "/" + n)
		b, _ := os.ReadFile(out[1] + "/" + n)
		if len(a) == 0 || !bytes.Equal(a, b) {
			t.Errorf("%s differs from one build to the next", n)
		}
	}
	var text bytes.Buffer
	if err = dump(out[0]+"/nl.awl", &text); err != nil || !strings.Contains(text.String(), "kocht\tkopen\n") {
		t.Error("dump:", err)
	}
	// a changed file is refused
	b, _ := os.ReadFile(out[0] + "/nl.awl")
	b[len(b)-5] ^= 1
	if err = os.WriteFile(out[0]+"/nl.awl", b, 0o600); err != nil {
		t.Fatal(err)
	}
	if verify(out[0]) == nil {
		t.Error("a changed list passed")
	}
}

// A word with too many bases loses them, but a base always stays a word of its own: "avoir" and "ai" must go on meeting.
func TestEveryBaseIsKnown(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("pairs", 0o700); err != nil {
		t.Fatal(err)
	}
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	for _, base := range strings.Fields("a b c d e f g") {
		_, _ = w.Write([]byte("much\t" + base + "x\nself\t" + base + "x\n"))
	}
	_, _ = w.Write([]byte("self\tself\nselves\tself\nmuches\tmuch\n"))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("pairs/many.tsv.gz", z.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _, err := buildList(Language{Tag: "en", Sources: []string{"many"}, Scripts: []string{"Latin"}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	_ = walk(b, func(k []byte) error {
		if f, v, _ := bytes.Cut(k, []byte{0}); len(f) > 2 {
			got = append(got, string(f)+" "+string(v))
		}
		return nil
	})
	if want := []string{"self \x00\x00", "selves \x00\x03f"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}
