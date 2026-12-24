package main

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

const (
	topWords = 20000 // of each language
	unknown  = 0.1   // what a count is worth when the list does not know the word: the counts hold words of other languages
)

// The first byte of a key says what it is; FORMAT.md has the rest.
const (
	keyWord  = 1
	keyThree = 3
	keyTwo   = 2
	keyOne   = 4
	keyTag   = 5
)

// quantum writes a probability as a byte: twelve steps for each factor of e.
func quantum(p float64) byte { return byte(min(255, max(0, math.Round(-12*math.Log(p))))) }

// knows reports whether a list holds a folded word.
func knows(list []byte, w string) bool {
	arcs := list[16:]
	at := binary.LittleEndian.Uint32(list[12:])
	for i := 0; i <= len(w); i++ {
		c := byte(0)
		if i < len(w) {
			c = w[i]
		}
		for ; ; at++ {
			u := binary.LittleEndian.Uint32(arcs[4*at:])
			if byte(u) == c {
				at = u >> toShift
				break
			}
			if u&lastArc != 0 {
				return false
			}
		}
		if at == 0 {
			return false
		}
	}
	return true
}

// Serbian is written in two alphabets, and its counts are of one.
var cyrillic = strings.NewReplacer("lj", "љ", "nj", "њ", "dž", "џ", "a", "а", "b", "б", "v", "в", "g", "г", "d", "д", "đ", "ђ", "e", "е", "ž", "ж",
	"z", "з", "i", "и", "j", "ј", "k", "к", "l", "л", "m", "м", "n", "н", "o", "о", "p", "п", "r", "р", "s", "с", "t", "т", "ć", "ћ", "u", "у",
	"f", "ф", "h", "х", "c", "ц", "č", "ч", "š", "ш")

func buildDetect(ls []Language, lists map[string][]byte) ([]byte, []string, error) {
	var keys [][]byte
	var from []string
	for i, l := range ls {
		from = append(from, l.Frequency)
		id := byte(i + 1)
		keys = append(keys, append([]byte{keyTag, id}, l.Tag...))
		type count struct {
			w string
			n float64
		}
		counts := map[string]float64{}
		add := func(w string, n float64) {
			if inScripts(w, l.Scripts) {
				counts[w] += n
			}
		}
		var bad error
		if err := lines(l.Frequency, func(w, c string) {
			n, err := strconv.ParseFloat(c, 64)
			if err != nil {
				bad = err
			}
			w = norm.NFC.String(strings.ToLower(w))
			if !knows(lists[l.Tag], fold(w)) {
				n *= unknown
			}
			add(w, n)
			if len(l.Scripts) == 2 {
				add(cyrillic.Replace(w), n)
			}
		}); err != nil || bad != nil {
			return nil, nil, cmp.Or(err, bad)
		}
		var top []count
		for w, n := range counts {
			top = append(top, count{w, n})
		}
		slices.SortFunc(top, func(a, b count) int { return cmp.Or(cmp.Compare(b.n, a.n), strings.Compare(a.w, b.w)) })
		total := 0.0
		for _, x := range top {
			total += x.n
		}
		var grams [4]map[string]float64 // by length in letters
		for n := range grams {
			grams[n] = map[string]float64{}
		}
		for j, x := range top {
			if j < topWords {
				keys = append(keys, append([]byte("\x01"+x.w+"\x00"), id, quantum(x.n/total)))
			}
			if !knows(lists[l.Tag], fold(x.w)) {
				continue
			}
			// the letters stand for the words that are not among the top ones, so a word counts nearly the same however common it is
			weight := 1 + math.Log(1+x.n)
			r := []rune("  " + x.w + " ")
			for k := 2; k < len(r); k++ {
				for n := 1; n <= 3; n++ {
					grams[n][string(r[k-n+1:k+1])] += weight
				}
			}
		}
		// P(c | what is before it), each length leaning on the shorter one
		sum := [4]map[string]float64{{}, {}, {}, {}}
		kinds := [4]map[string]float64{{}, {}, {}, {}}
		var sorted [4][]string
		for n := 1; n <= 3; n++ {
			for g := range grams[n] {
				sorted[n] = append(sorted[n], g)
			}
			slices.Sort(sorted[n]) // floats are added in one order, so that the file is the same every time
			for _, g := range sorted[n] {
				c := []rune(g)
				ctx := string(c[:n-1])
				sum[n][ctx] += grams[n][g]
				kinds[n][ctx]++
			}
		}
		prob := map[string]float64{}
		for n := 1; n <= 3; n++ {
			for _, g := range sorted[n] {
				c := []rune(g)
				ctx := string(c[:n-1])
				p := grams[n][g] / sum[n][ctx]
				if n > 1 {
					lean := kinds[n][ctx] / (kinds[n][ctx] + sum[n][ctx]/8)
					p = (1-lean)*p + lean*prob[string(c[1:])]
				}
				prob[g] = p
				keys = append(keys, append([]byte(string(rune([]byte{0, keyOne, keyTwo, keyThree}[n]))+g+"\x00"), id, quantum(p)))
			}
		}
	}
	slices.SortFunc(keys, bytes.Compare)
	a := newAutomaton()
	for _, k := range keys {
		if err := a.add(k); err != nil {
			return nil, nil, err
		}
	}
	b, err := a.bytes()
	return b, from, err
}

func readLists(dir string, ls []Language) (map[string][]byte, error) {
	o := map[string][]byte{}
	for _, l := range ls {
		b, err := os.ReadFile(fmt.Sprintf("%s/%s.awl", dir, l.Tag))
		if err != nil {
			return nil, err
		}
		o[l.Tag] = b
	}
	return o, nil
}
