// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

// Package qr draws QR codes (ISO/IEC 18004) of short texts -- the links a
// device's proxy app imports, an invitation -- as a PNG or as text for a terminal.
// Byte mode, error correction level M (15% of the code may be lost), versions 1 to
// 13: up to 331 bytes.
package qr

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
)

// Code is a drawn QR code: Size modules square, true for dark.
type Code struct {
	Size    int
	modules [][]bool
}

// ErrTooLong is returned for a text longer than a version 13 code holds.
var ErrTooLong = errors.New("qr: text too long (331 bytes at most)")

// blocks is level M's error correction for a version: EC codewords per
// block, and the blocks of the two groups with their data codewords.
type blocks struct{ ec, n1, d1, n2, d2 int }

var levelM = [14]blocks{
	1: {10, 1, 16, 0, 0}, 2: {16, 1, 28, 0, 0}, 3: {26, 1, 44, 0, 0},
	4: {18, 2, 32, 0, 0}, 5: {24, 2, 43, 0, 0}, 6: {16, 4, 27, 0, 0},
	7: {18, 4, 31, 0, 0}, 8: {22, 2, 38, 2, 39}, 9: {22, 3, 36, 2, 37},
	10: {26, 4, 43, 1, 44}, 11: {30, 1, 50, 4, 51}, 12: {22, 6, 36, 2, 37},
	13: {22, 8, 37, 1, 38},
}

func (b blocks) data() int { return b.n1*b.d1 + b.n2*b.d2 }

// Encode draws text.
func Encode(text []byte) (*Code, error) {
	ver := 0
	for v := 1; v < len(levelM); v++ {
		countBits := 8
		if v >= 10 {
			countBits = 16
		}
		if 4+countBits+8*len(text) <= 8*levelM[v].data() {
			ver = v
			break
		}
	}
	if ver == 0 {
		return nil, ErrTooLong
	}
	codewords := interleave(ver, dataCodewords(ver, text))
	c := newGrid(ver)
	c.place(codewords)
	best, bestScore := -1, 0
	for m := 0; m < 8; m++ {
		t := c.copy()
		t.mask(m)
		t.formatBits(m)
		if s := t.penalty(); best < 0 || s < bestScore {
			best, bestScore = m, s
		}
	}
	c.mask(best)
	c.formatBits(best)
	return &Code{Size: c.size, modules: c.dark}, nil
}

// dataCodewords is the bit stream: mode, count, the bytes, a terminator, and
// padding to the version's data capacity.
func dataCodewords(ver int, text []byte) []byte {
	var w bitWriter
	w.put(0b0100, 4)
	if ver >= 10 {
		w.put(uint32(len(text)), 16)
	} else {
		w.put(uint32(len(text)), 8)
	}
	for _, b := range text {
		w.put(uint32(b), 8)
	}
	capBits := 8 * levelM[ver].data()
	w.put(0, min(4, capBits-w.n))
	for w.n%8 != 0 {
		w.put(0, 1)
	}
	for pad := []uint32{0xEC, 0x11}; w.n < capBits; pad[0], pad[1] = pad[1], pad[0] {
		w.put(pad[0], 8)
	}
	return w.b
}

type bitWriter struct {
	b []byte
	n int
}

func (w *bitWriter) put(v uint32, bits int) {
	for i := bits - 1; i >= 0; i-- {
		if w.n%8 == 0 {
			w.b = append(w.b, 0)
		}
		if v>>uint(i)&1 == 1 {
			w.b[w.n/8] |= 0x80 >> uint(w.n%8)
		}
		w.n++
	}
}

// interleave splits the data into the version's blocks, adds each block's
// Reed-Solomon codewords, and interleaves them as the symbol carries them.
func interleave(ver int, data []byte) []byte {
	b := levelM[ver]
	var blks [][]byte
	off := 0
	for i := 0; i < b.n1+b.n2; i++ {
		n := b.d1
		if i >= b.n1 {
			n = b.d2
		}
		blks = append(blks, data[off:off+n])
		off += n
	}
	gen := rsGenerator(b.ec)
	var out []byte
	for i := 0; i < max(b.d1, b.d2); i++ {
		for _, blk := range blks {
			if i < len(blk) {
				out = append(out, blk[i])
			}
		}
	}
	ecs := make([][]byte, len(blks))
	for i, blk := range blks {
		ecs[i] = rsRemainder(blk, gen)
	}
	for i := 0; i < b.ec; i++ {
		for _, ec := range ecs {
			out = append(out, ec[i])
		}
	}
	return out
}

// GF(256) with the polynomial x^8+x^4+x^3+x^2+1.
func gfMul(a, b byte) byte {
	var p byte
	for b != 0 {
		if b&1 != 0 {
			p ^= a
		}
		hi := a & 0x80
		a <<= 1
		if hi != 0 {
			a ^= 0x1D
		}
		b >>= 1
	}
	return p
}

// rsGenerator is the product of (x - 2^i) for i below n, highest power
// first, without its leading 1.
func rsGenerator(n int) []byte {
	g := make([]byte, n)
	g[n-1] = 1
	root := byte(1)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			g[j] = gfMul(g[j], root)
			if j+1 < n {
				g[j] ^= g[j+1]
			}
		}
		root = gfMul(root, 2)
	}
	return g
}

func rsRemainder(data, gen []byte) []byte {
	r := make([]byte, len(gen))
	for _, b := range data {
		f := b ^ r[0]
		copy(r, r[1:])
		r[len(r)-1] = 0
		for i := range r {
			r[i] ^= gfMul(gen[i], f)
		}
	}
	return r
}

type grid struct {
	ver, size int
	dark, fn  [][]bool // fn: a function module, which data and masks leave alone
}

func newGrid(ver int) *grid {
	n := 17 + 4*ver
	g := &grid{ver: ver, size: n}
	g.dark, g.fn = make([][]bool, n), make([][]bool, n)
	for i := range g.dark {
		g.dark[i], g.fn[i] = make([]bool, n), make([]bool, n)
	}
	for i := 0; i < n; i++ { // timing
		g.set(6, i, i%2 == 0)
		g.set(i, 6, i%2 == 0)
	}
	g.finder(3, 3)
	g.finder(n-4, 3)
	g.finder(3, n-4)
	pos := alignmentPositions(ver)
	for i, a := range pos {
		for j, b := range pos {
			if (i == 0 && j == 0) || (i == 0 && j == len(pos)-1) || (i == len(pos)-1 && j == 0) {
				continue // where the finders are
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					g.set(a+dx, b+dy, max(abs(dx), abs(dy)) != 1)
				}
			}
		}
	}
	g.formatBits(0) // reserves the format areas; drawn again once the mask is chosen
	if ver >= 7 {
		rem := ver
		for i := 0; i < 12; i++ {
			rem = rem<<1 ^ (rem>>11)*0x1F25
		}
		bits := ver<<12 | rem
		for i := 0; i < 18; i++ {
			bit := bits>>uint(i)&1 == 1
			a, b := n-11+i%3, i/3
			g.set(a, b, bit)
			g.set(b, a, bit)
		}
	}
	return g
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// set marks a function module at column x, row y.
func (g *grid) set(x, y int, dark bool) {
	g.dark[y][x] = dark
	g.fn[y][x] = true
}

// finder draws a finder pattern centred at x, y, with its light separator.
func (g *grid) finder(x, y int) {
	for dy := -4; dy <= 4; dy++ {
		for dx := -4; dx <= 4; dx++ {
			xx, yy := x+dx, y+dy
			if xx < 0 || yy < 0 || xx >= g.size || yy >= g.size {
				continue
			}
			d := max(abs(dx), abs(dy))
			g.set(xx, yy, d != 2 && d != 4)
		}
	}
}

func alignmentPositions(ver int) []int {
	if ver == 1 {
		return nil
	}
	num := ver/7 + 2
	step := (ver*4 + num*2 + 1) / (num*2 - 2) * 2
	out := make([]int, num)
	out[0] = 6
	for i, p := num-1, 17+4*ver-7; i >= 1; i, p = i-1, p-step {
		out[i] = p
	}
	return out
}

// formatBits draws the format information for level M and mask m, twice.
func (g *grid) formatBits(m int) {
	data := 0<<3 | m // level M is 00
	rem := data
	for i := 0; i < 10; i++ {
		rem = rem<<1 ^ (rem>>9)*0x537
	}
	bits := (data<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return bits>>uint(i)&1 == 1 }
	n := g.size
	for i := 0; i <= 5; i++ {
		g.set(8, i, bit(i))
	}
	g.set(8, 7, bit(6))
	g.set(8, 8, bit(7))
	g.set(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		g.set(14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		g.set(n-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		g.set(8, n-15+i, bit(i))
	}
	g.set(8, n-8, true) // the dark module
}

// place lays the codewords in the two-column zigzag, from the bottom right.
func (g *grid) place(data []byte) {
	i := 0
	for right := g.size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5 // the vertical timing pattern
		}
		for vert := 0; vert < g.size; vert++ {
			for j := 0; j < 2; j++ {
				x := right - j
				y := vert
				if (right+1)&2 == 0 {
					y = g.size - 1 - vert // going up
				}
				if !g.fn[y][x] && i < len(data)*8 {
					g.dark[y][x] = data[i>>3]>>uint(7-i&7)&1 == 1
					i++
				}
			}
		}
	}
}

func (g *grid) mask(m int) {
	for y := 0; y < g.size; y++ {
		for x := 0; x < g.size; x++ {
			if g.fn[y][x] {
				continue
			}
			var flip bool
			switch m {
			case 0:
				flip = (x+y)%2 == 0
			case 1:
				flip = y%2 == 0
			case 2:
				flip = x%3 == 0
			case 3:
				flip = (x+y)%3 == 0
			case 4:
				flip = (x/3+y/2)%2 == 0
			case 5:
				flip = x*y%2+x*y%3 == 0
			case 6:
				flip = (x*y%2+x*y%3)%2 == 0
			case 7:
				flip = ((x+y)%2+x*y%3)%2 == 0
			}
			if flip {
				g.dark[y][x] = !g.dark[y][x]
			}
		}
	}
}

func (g *grid) copy() *grid {
	c := &grid{ver: g.ver, size: g.size, dark: make([][]bool, g.size), fn: g.fn}
	for i := range g.dark {
		c.dark[i] = append([]bool(nil), g.dark[i]...)
	}
	return c
}

// penalty scores a masked symbol by the standard's four rules: lower reads
// more easily.
func (g *grid) penalty() int {
	n := g.size
	at := func(x, y int, col bool) bool {
		if x < 0 || x >= n {
			return false // the quiet zone is light
		}
		if col {
			return g.dark[x][y]
		}
		return g.dark[y][x]
	}
	score := 0
	for _, col := range []bool{false, true} {
		for y := 0; y < n; y++ {
			run := 1
			for x := 1; x <= n; x++ {
				if x < n && at(x, y, col) == at(x-1, y, col) {
					run++
					continue
				}
				if run >= 5 {
					score += 3 + run - 5
				}
				run = 1
			}
			for x := -4; x+7 <= n+4; x++ { // 1011101 with four light modules on a side, the quiet zone light
				p := func(i int) bool { return at(x+i, y, col) }
				core := p(4) && !p(5) && p(6) && p(7) && p(8) && !p(9) && p(10)
				left := !p(0) && !p(1) && !p(2) && !p(3)
				core2 := p(0) && !p(1) && p(2) && p(3) && p(4) && !p(5) && p(6)
				right := !p(7) && !p(8) && !p(9) && !p(10)
				if (core && left) || (core2 && right) {
					score += 40
				}
			}
		}
	}
	darkN := 0
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if g.dark[y][x] {
				darkN++
			}
			if x+1 < n && y+1 < n {
				d := g.dark[y][x]
				if g.dark[y][x+1] == d && g.dark[y+1][x] == d && g.dark[y+1][x+1] == d {
					score += 3
				}
			}
		}
	}
	pct := darkN * 100 / (n * n)
	score += abs(pct-50) / 5 * 10
	return score
}

// PNG draws the code with scale pixels a module and a quiet zone of border
// modules.
func (c *Code) PNG(scale, border int) ([]byte, error) {
	n := (c.Size + 2*border) * scale
	img := image.NewGray(image.Rect(0, 0, n, n))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if !c.modules[y][x] {
				continue
			}
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					img.SetGray((x+border)*scale+dx, (y+border)*scale+dy, color.Gray{0})
				}
			}
		}
	}
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), err
}

// Terminal draws the code for a terminal, two rows of modules a line in
// half blocks, light on dark terminals as on light ones (the quiet zone and
// the light modules are drawn, the dark ones left as spaces).
func (c *Code) Terminal() string {
	const border = 2
	n := c.Size + 2*border
	light := func(x, y int) bool {
		x, y = x-border, y-border
		if x < 0 || y < 0 || x >= c.Size || y >= c.Size {
			return true
		}
		return !c.modules[y][x]
	}
	var b strings.Builder
	for y := 0; y < n; y += 2 {
		for x := 0; x < n; x++ {
			top, bottom := light(x, y), y+1 < n && light(x, y+1)
			switch {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}
