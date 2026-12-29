// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package names

import (
	"encoding/binary"
	"hash/maphash"
)

// listed is the names the lists have, each with the number of its list: all in one
// run of bytes, and found by their hash. A list of a hundred thousand takes four
// megabytes so, not the forty of a map to rules, and the garbage collector has
// nothing to follow in it.
type listed struct {
	seed  maphash.Seed
	text  []byte   // of each name its list, in two bytes, its length in one, and itself
	slots []uint32 // where in text one begins, and 1, at its hash or the next free place after; 0: none
	n     int
}

const listedHead = 3

// slot is where name is, or would be, and its place in text.
func (t *listed) slot(name string) (i uint64, at int, ok bool) {
	last := uint64(len(t.slots) - 1)
	for i = maphash.String(t.seed, name) & last; t.slots[i] != 0; i = (i + 1) & last {
		at = int(t.slots[i] - 1)
		if string(t.text[at+listedHead:at+listedHead+int(t.text[at+2])]) == name {
			return i, at, true
		}
	}
	return i, len(t.text), false
}

func (t *listed) find(name string) (list uint16, ok bool) {
	if t.n == 0 {
		return 0, false
	}
	_, at, ok := t.slot(name)
	if ok {
		list = binary.LittleEndian.Uint16(t.text[at:])
	}
	return list, ok
}

// put has list have name, and returns the one that had it, if one did.
func (t *listed) put(name string, list uint16) (was uint16, had bool) {
	if 4*t.n >= 3*len(t.slots) {
		t.grow()
	}
	i, at, had := t.slot(name)
	if had {
		was = binary.LittleEndian.Uint16(t.text[at:])
		binary.LittleEndian.PutUint16(t.text[at:], list)
		return was, true
	}
	t.text = append(binary.LittleEndian.AppendUint16(t.text, list), byte(len(name)))
	t.text = append(t.text, name...)
	t.slots[i] = uint32(at + 1)
	t.n++
	return 0, false
}

func (t *listed) grow() {
	if t.slots == nil {
		t.seed = maphash.MakeSeed()
	}
	t.slots = make([]uint32, max(64, 2*len(t.slots)))
	last := uint64(len(t.slots) - 1)
	for at := 0; at < len(t.text); at += listedHead + int(t.text[at+2]) {
		i := maphash.Bytes(t.seed, t.text[at+listedHead:at+listedHead+int(t.text[at+2])]) & last
		for t.slots[i] != 0 {
			i = (i + 1) & last
		}
		t.slots[i] = uint32(at + 1)
	}
}
