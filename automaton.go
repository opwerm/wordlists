package main

import (
	"encoding/binary"
	"fmt"
)

// The file format is in FORMAT.md: a minimal automaton over the bytes of sorted keys.
const (
	magic    = "atomwl\x00\x01"
	lastArc  = 1 << 8
	endOfKey = 1 << 9
	toShift  = 10
	maxArcs  = 1 << (32 - toShift)
)

type arc struct {
	label byte
	end   bool
	to    uint32
}

// automaton takes keys in order and keeps one copy of every equal ending (Daciuk and others, 2000).
type automaton struct {
	arcs  []uint32
	known map[string]uint32
	path  [][]arc // the open nodes along the last key
	last  []byte
	keys  int
	buf   []byte
}

func newAutomaton() *automaton {
	return &automaton{arcs: []uint32{0}, known: map[string]uint32{}, path: make([][]arc, 1)}
}

// close writes the node at depth d and gives its place.
func (a *automaton) close(d int) uint32 {
	n := a.path[d]
	if len(n) == 0 {
		return 0
	}
	a.buf = a.buf[:0]
	for i, x := range n {
		u := uint32(x.label) | x.to<<toShift
		if i == len(n)-1 {
			u |= lastArc
		}
		if x.end {
			u |= endOfKey
		}
		a.buf = binary.LittleEndian.AppendUint32(a.buf, u)
	}
	at, ok := a.known[string(a.buf)]
	if !ok {
		at = uint32(len(a.arcs))
		a.known[string(a.buf)] = at
		for i := 0; i < len(a.buf); i += 4 {
			a.arcs = append(a.arcs, binary.LittleEndian.Uint32(a.buf[i:]))
		}
	}
	return at
}

func (a *automaton) shrink(to int) {
	for d := len(a.last); d > to; d-- {
		at := a.close(d)
		up := a.path[d-1]
		up[len(up)-1].to = at
		a.path[d] = a.path[d][:0]
	}
}

func (a *automaton) add(key []byte) error {
	c := 0
	for c < len(key) && c < len(a.last) && key[c] == a.last[c] {
		c++
	}
	if len(key) == 0 || a.keys > 0 && (c == len(key) || c < len(a.last) && key[c] < a.last[c]) {
		return fmt.Errorf("keys out of order: %q after %q", key, a.last)
	}
	a.shrink(c)
	for d := c; d < len(key); d++ {
		a.path[d] = append(a.path[d], arc{label: key[d], end: d == len(key)-1})
		if len(a.path) == d+1 {
			a.path = append(a.path, nil)
		}
	}
	a.last = append(a.last[:0], key...)
	a.keys++
	return nil
}

func (a *automaton) bytes() ([]byte, error) {
	a.shrink(0)
	root := a.close(0)
	if len(a.arcs) > maxArcs {
		return nil, fmt.Errorf("%d arcs, and the format holds %d", len(a.arcs), maxArcs)
	}
	b := []byte(magic)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(a.arcs)))
	b = binary.LittleEndian.AppendUint32(b, root)
	for _, u := range a.arcs {
		b = binary.LittleEndian.AppendUint32(b, u)
	}
	return b, nil
}

// walk calls f with every key of a file, in order. It is the check of what was written, and the text form of a list.
func walk(file []byte, f func(key []byte) error) error {
	if len(file) < 16 || string(file[:8]) != magic {
		return fmt.Errorf("not a word list of this format")
	}
	arcs := file[16:]
	if uint32(len(arcs)/4) != binary.LittleEndian.Uint32(file[8:]) {
		return fmt.Errorf("the file is cut")
	}
	var down func(at uint32, key []byte) error
	down = func(at uint32, key []byte) error {
		for ; ; at++ {
			u := binary.LittleEndian.Uint32(arcs[4*at:])
			k := append(key, byte(u))
			if u&endOfKey != 0 {
				if err := f(k); err != nil {
					return err
				}
			}
			if to := u >> toShift; to != 0 {
				if err := down(to, k); err != nil {
					return err
				}
			}
			if u&lastArc != 0 {
				return nil
			}
		}
	}
	return down(binary.LittleEndian.Uint32(file[12:]), nil)
}
