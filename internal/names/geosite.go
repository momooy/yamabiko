// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package names

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
)

// A file of categories, geosite.dat, has lists of names under a word each: "netflix",
// "category-ads-all". It is made of protocol buffers,
//
//	file:     repeated 1 category
//	category: 1 word | repeated 2 entry
//	entry:    1 kind | 2 value | repeated 3 mark{1 word}
//
// and some of the entries of a category are marked: "google@cn" is those of google that have the
// mark cn.

// Categories is where the file is had from, unless the configuration says (route.geosite).
const Categories = "https://github.com/v2fly/domain-list-community/releases/latest/download/dlc.dat"

const (
	ofKeyword = 0
	ofPattern = 1
	ofSuffix  = 2
	ofName    = 3

	maxCategory = 32 << 20
)

var (
	errNoCategories = errors.New("it is not a file of categories (geosite.dat)")
	errNoCategory   = errors.New("there is no such category")
)

// ReadCategory reads one category of the file at path. The others, a thousand and more, are passed over.
func ReadCategory(path, category string) (List, error) {
	f, err := os.Open(path)
	if err != nil {
		return List{}, err
	}
	defer f.Close()
	list, err := categoryOf(bufio.NewReaderSize(f, 64<<10), category)
	if err != nil {
		return List{}, fmt.Errorf("%s: %w", path, err)
	}
	return list, nil
}

func categoryOf(r *bufio.Reader, category string) (list List, err error) {
	word, mark, _ := strings.Cut(strings.ToLower(category), "@")
	name, size := "", 0
	for name != word {
		if name, size, err = nextCategory(r, size); err == io.EOF {
			return List{}, errNoCategory
		} else if err != nil {
			return List{}, err
		}
	}
	b := make([]byte, size)
	if _, err := io.ReadFull(r, b); err != nil {
		return List{}, errNoCategories
	}
	for len(b) > 0 {
		f, rest, ok := field(b)
		if !ok || f.tag == 2 && !list.take(f.bytes, mark) {
			return List{}, errNoCategories
		}
		b = rest
	}
	if list.entries() == 0 {
		return List{}, errNoCategory
	}
	return list, nil
}

// CategoriesIn are the words of the categories that r has, all of them, in order.
func CategoriesIn(r io.Reader) (words []string, err error) {
	in, word, size := bufio.NewReaderSize(r, 64<<10), "", 0
	for {
		if word, size, err = nextCategory(in, size); err == io.EOF && len(words) > 0 {
			slices.Sort(words)
			return words, nil
		} else if err != nil {
			return nil, errNoCategories
		}
		words = append(words, word)
	}
}

// nextCategory passes over what is left of the category before, so many bytes, and is the word of the next, which is its
// sop, and how long that one is.
func nextCategory(r *bufio.Reader, left int) (word string, size int, err error) {
	if _, err := r.Discard(left); err != nil {
		return "", 0, errNoCategories
	}
	if _, err := r.Peek(1); err != nil {
		return "", 0, err
	}
	tag, err := binary.ReadUvarint(r)
	if err != nil || tag != 1<<3|2 {
		return "", 0, errNoCategories
	}
	long, err := binary.ReadUvarint(r)
	if err != nil || long > maxCategory {
		return "", 0, errNoCategories
	}
	head, _ := r.Peek(int(min(long, 256)))
	f, _, ok := field(head)
	if !ok || f.tag != 1 {
		return "", 0, errNoCategories
	}
	return strings.ToLower(string(f.bytes)), int(long), nil
}

// take adds an entry to l, if it has the mark that is asked for.
func (l *List) take(b []byte, mark string) (ok bool) {
	kind, value, marked := uint64(ofKeyword), "", mark == ""
	for len(b) > 0 {
		f, rest, ok := field(b)
		if !ok {
			return false
		}
		b = rest
		switch f.tag {
		case 1:
			kind = f.number
		case 2:
			value = string(f.bytes)
		case 3:
			if m, _, ok := field(f.bytes); ok && m.tag == 1 && strings.EqualFold(string(m.bytes), mark) {
				marked = true
			}
		}
	}
	if !marked {
		return true
	}
	switch name := cleanName(value); {
	case (kind == ofSuffix || kind == ofName) && validName(name):
		l.Names = append(l.Names, name)
	case kind == ofKeyword && value != "":
		l.Keywords = append(l.Keywords, strings.ToLower(value))
	case kind == ofPattern:
		if re, err := regexp.Compile(value); err == nil {
			l.Patterns = append(l.Patterns, re)
			break
		}
		fallthrough
	default:
		l.Skipped++
	}
	return true
}

// piece is one field of a message, a flit: the least of it that can be read by itself.
type piece struct {
	tag    uint64
	number uint64
	bytes  []byte
}

func field(b []byte) (p piece, rest []byte, ok bool) {
	tag, n := binary.Uvarint(b)
	v, m := binary.Uvarint(b[max(n, 0):])
	if n <= 0 || m <= 0 {
		return p, nil, false
	}
	rest = b[n+m:]
	switch kind := tag & 7; {
	case kind == 0:
		return piece{tag: tag >> 3, number: v}, rest, true
	case kind == 2 && v <= uint64(len(rest)):
		return piece{tag: tag >> 3, bytes: rest[:v]}, rest[v:], true
	}
	return p, nil, false
}
