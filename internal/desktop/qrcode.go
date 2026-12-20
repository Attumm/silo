package desktop

import (
	"errors"
	"fmt"
	"strings"
)

// qrVersionSpec holds ISO/IEC 18004 parameters for EC Level L (Versions 1..6).
type qrVersionSpec struct {
	version       int
	size          int
	dataCodewords int
	ecPerBlock    int
	numBlocks     int
	alignCoord    int // second alignment coordinate besides 6 (0 for v1)
}

var qrSpecsL = []qrVersionSpec{
	{version: 1, size: 21, dataCodewords: 19, ecPerBlock: 7, numBlocks: 1, alignCoord: 0},
	{version: 2, size: 25, dataCodewords: 34, ecPerBlock: 10, numBlocks: 1, alignCoord: 18},
	{version: 3, size: 29, dataCodewords: 55, ecPerBlock: 15, numBlocks: 1, alignCoord: 22},
	{version: 4, size: 33, dataCodewords: 80, ecPerBlock: 20, numBlocks: 1, alignCoord: 26},
	{version: 5, size: 37, dataCodewords: 108, ecPerBlock: 26, numBlocks: 1, alignCoord: 30},
	{version: 6, size: 41, dataCodewords: 136, ecPerBlock: 18, numBlocks: 2, alignCoord: 34},
}

var (
	qrGFExp [512]byte
	qrGFLog [256]byte
)

func init() {
	x := 1
	for i := 0; i < 255; i++ {
		qrGFExp[i] = byte(x)
		qrGFExp[i+255] = byte(x)
		qrGFLog[x] = byte(i)
		x <<= 1
		if x&0x100 != 0 {
			x ^= 0x11D
		}
	}
}

func qrGFMul(a, b byte) byte {
	if a == 0 || b == 0 {
		return 0
	}
	return qrGFExp[int(qrGFLog[a])+int(qrGFLog[b])]
}

func qrRSGeneratorPoly(degree int) []byte {
	poly := []byte{1}
	for i := 0; i < degree; i++ {
		next := make([]byte, len(poly)+1)
		root := qrGFExp[i]
		for j, c := range poly {
			next[j] ^= c
			next[j+1] ^= qrGFMul(c, root)
		}
		poly = next
	}
	return poly
}

func qrRSRemainder(data []byte, degree int) []byte {
	gen := qrRSGeneratorPoly(degree)
	rem := make([]byte, degree)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[degree-1] = 0
		for j := 0; j < degree; j++ {
			rem[j] ^= qrGFMul(gen[j+1], factor)
		}
	}
	return rem
}

// RenderQRSVG encodes text (up to 134 UTF-8 bytes) as a standards-compliant
// ISO/IEC 18004 QR Code SVG (4-module quiet zone, Granary Amber #1C1917 modules on #FFFFFF) using 100% Go stdlib.
func RenderQRSVG(text string) (string, error) {
	return RenderQRSVGThemed(text, false)
}

// RenderQRSVGThemed encodes text as an ISO/IEC 18004 QR Code SVG with a 4-module quiet zone.
// Modules are always #1C1917 on a light surface (#FFFFFF in light mode, #F5F0E8 in dark mode).
func RenderQRSVGThemed(text string, darkTheme bool) (string, error) {
	payload := []byte(text)
	if len(payload) == 0 {
		return "", errors.New("qr payload cannot be empty")
	}

	var spec qrVersionSpec
	found := false
	for _, s := range qrSpecsL {
		// Byte mode overhead in v1..9: 4-bit mode (0100) + 8-bit count = 12 bits (< 2 bytes)
		if len(payload)+2 <= s.dataCodewords {
			spec = s
			found = true
			break
		}
	}
	if !found {
		return "", fmt.Errorf("qr payload too long (%d bytes; max 134)", len(payload))
	}

	// 1. Bitstream construction: mode 0100 + 8-bit length + bytes + terminator + pad bytes
	bits := make([]byte, 0, spec.dataCodewords*8)
	appendBits := func(val int, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, byte((val>>i)&1))
		}
	}
	appendBits(0b0100, 4)
	appendBits(len(payload), 8)
	for _, b := range payload {
		appendBits(int(b), 8)
	}
	maxBits := spec.dataCodewords * 8
	for i := 0; i < 4 && len(bits) < maxBits; i++ {
		bits = append(bits, 0)
	}
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}
	dataBytes := make([]byte, 0, spec.dataCodewords)
	for i := 0; i < len(bits); i += 8 {
		var cw byte
		for j := 0; j < 8; j++ {
			cw = (cw << 1) | bits[i+j]
		}
		dataBytes = append(dataBytes, cw)
	}
	padSeq := [2]byte{0xEC, 0x11}
	for i := 0; len(dataBytes) < spec.dataCodewords; i++ {
		dataBytes = append(dataBytes, padSeq[i%2])
	}

	// 2. Reed-Solomon ECC & block interleaving
	blockDataLen := spec.dataCodewords / spec.numBlocks
	dataBlocks := make([][]byte, spec.numBlocks)
	ecBlocks := make([][]byte, spec.numBlocks)
	for b := 0; b < spec.numBlocks; b++ {
		db := dataBytes[b*blockDataLen : (b+1)*blockDataLen]
		dataBlocks[b] = db
		ecBlocks[b] = qrRSRemainder(db, spec.ecPerBlock)
	}
	finalCodewords := make([]byte, 0, spec.dataCodewords+spec.numBlocks*spec.ecPerBlock)
	for i := 0; i < blockDataLen; i++ {
		for b := 0; b < spec.numBlocks; b++ {
			finalCodewords = append(finalCodewords, dataBlocks[b][i])
		}
	}
	for i := 0; i < spec.ecPerBlock; i++ {
		for b := 0; b < spec.numBlocks; b++ {
			finalCodewords = append(finalCodewords, ecBlocks[b][i])
		}
	}

	// 3. Matrix initialization & function patterns
	n := spec.size
	modules := make([][]bool, n)
	isFunc := make([][]bool, n)
	for r := 0; r < n; r++ {
		modules[r] = make([]bool, n)
		isFunc[r] = make([]bool, n)
	}
	setFunc := func(r, c int, dark bool) {
		if r >= 0 && r < n && c >= 0 && c < n {
			modules[r][c] = dark
			isFunc[r][c] = true
		}
	}
	drawFinder := func(topR, leftC int) {
		for dr := -1; dr <= 7; dr++ {
			for dc := -1; dc <= 7; dc++ {
				dark := dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6 &&
					(dr == 0 || dr == 6 || dc == 0 || dc == 6 || (dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4))
				setFunc(topR+dr, leftC+dc, dark)
			}
		}
	}
	drawFinder(0, 0)
	drawFinder(0, n-7)
	drawFinder(n-7, 0)

	if spec.alignCoord > 0 {
		cr, cc := spec.alignCoord, spec.alignCoord
		for dr := -2; dr <= 2; dr++ {
			for dc := -2; dc <= 2; dc++ {
				dark := dr == -2 || dr == 2 || dc == -2 || dc == 2 || (dr == 0 && dc == 0)
				setFunc(cr+dr, cc+dc, dark)
			}
		}
	}

	for i := 8; i < n-8; i++ {
		if !isFunc[6][i] {
			setFunc(6, i, i%2 == 0)
		}
		if !isFunc[i][6] {
			setFunc(i, 6, i%2 == 0)
		}
	}
	// Fixed dark module + reserved format-info slots
	setFunc(n-8, 8, true)
	for i := 0; i <= 8; i++ {
		if !isFunc[8][i] {
			setFunc(8, i, false)
		}
		if !isFunc[i][8] {
			setFunc(i, 8, false)
		}
	}
	for i := 0; i < 8; i++ {
		setFunc(8, n-1-i, false)
	}
	for i := 0; i < 7; i++ {
		setFunc(n-1-i, 8, false)
	}

	// 4. Zig-zag upward/downward 2-column data bit placement
	bitIdx := 0
	totalBits := len(finalCodewords) * 8
	upward := true
	for right := n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for step := 0; step < n; step++ {
			r := step
			if upward {
				r = n - 1 - step
			}
			for dx := 0; dx < 2; dx++ {
				c := right - dx
				if isFunc[r][c] {
					continue
				}
				dark := false
				if bitIdx < totalBits {
					cw := finalCodewords[bitIdx>>3]
					dark = ((cw >> (7 - (bitIdx & 7))) & 1) == 1
					bitIdx++
				}
				modules[r][c] = dark
			}
		}
		upward = !upward
	}

	// 5. Evaluate all 8 masks and choose lowest penalty score
	bestMask := 0
	bestGrid := ([][]bool)(nil)
	bestPenalty := int(^uint(0) >> 1)

	for mask := 0; mask < 8; mask++ {
		cand := make([][]bool, n)
		for r := 0; r < n; r++ {
			cand[r] = make([]bool, n)
			copy(cand[r], modules[r])
			for c := 0; c < n; c++ {
				if isFunc[r][c] {
					continue
				}
				if qrMaskBit(mask, r, c) {
					cand[r][c] = !cand[r][c]
				}
			}
		}
		qrWriteFormatBits(cand, n, mask)
		pen := qrPenaltyScore(cand, n)
		if pen < bestPenalty {
			bestPenalty = pen
			bestMask = mask
			bestGrid = cand
		}
	}
	_ = bestMask

	// 6. Render crisp scalable 220x220 SVG with full 4-module ISO/IEC 18004 quiet zone
	const quiet = 4
	view := n + quiet*2
	bgHex := "#FFFFFF"
	if darkTheme {
		bgHex = "#F5F0E8"
	}
	var sb strings.Builder
	sb.Grow(4096)
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" width="220" height="220" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, view, view)
	fmt.Fprintf(&sb, `<rect width="%d" height="%d" rx="2" fill="%s"/>`, view, view, bgHex)
	sb.WriteString(`<path fill="#1C1917" d="`)
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if bestGrid[r][c] {
				fmt.Fprintf(&sb, "M%d,%dh1v1h-1z", c+quiet, r+quiet)
			}
		}
	}
	sb.WriteString(`"/></svg>`)
	return sb.String(), nil
}

func qrMaskBit(mask, r, c int) bool {
	switch mask {
	case 0:
		return (r+c)%2 == 0
	case 1:
		return r%2 == 0
	case 2:
		return c%3 == 0
	case 3:
		return (r+c)%3 == 0
	case 4:
		return (r/2+c/3)%2 == 0
	case 5:
		return (r*c)%2+(r*c)%3 == 0
	case 6:
		return ((r*c)%2+(r*c)%3)%2 == 0
	default:
		return (((r+c)%2)+((r*c)%3))%2 == 0
	}
}

func qrWriteFormatBits(grid [][]bool, n int, mask int) {
	// EC Level L indicator = 01
	data := (0b01 << 3) | mask
	rem := data << 10
	for i := 14; i >= 10; i-- {
		if (rem>>i)&1 != 0 {
			rem ^= 0x537 << (i - 10)
		}
	}
	bits := ((data << 10) | rem) ^ 0x5412
	bit := func(idx int) bool { return ((bits >> idx) & 1) == 1 }

	// Top-left horizontal (bits 14..7) & vertical (bits 6..0)
	tlCols := [8]int{0, 1, 2, 3, 4, 5, 7, 8}
	for i, c := range tlCols {
		grid[8][c] = bit(14 - i)
	}
	tlRows := [7]int{7, 5, 4, 3, 2, 1, 0}
	for i, r := range tlRows {
		grid[r][8] = bit(6 - i)
	}
	// Bottom-left vertical (bits 14..8) & top-right horizontal (bits 7..0)
	for i := 0; i < 7; i++ {
		grid[n-1-i][8] = bit(14 - i)
	}
	for i := 0; i < 8; i++ {
		grid[8][n-8+i] = bit(7 - i)
	}
}

func qrPenaltyScore(grid [][]bool, n int) int {
	score := 0
	// Rule 1: runs of >= 5 identical modules in rows & cols
	for r := 0; r < n; r++ {
		run := 1
		for c := 1; c < n; c++ {
			if grid[r][c] == grid[r][c-1] {
				run++
			} else {
				if run >= 5 {
					score += 3 + (run - 5)
				}
				run = 1
			}
		}
		if run >= 5 {
			score += 3 + (run - 5)
		}
	}
	for c := 0; c < n; c++ {
		run := 1
		for r := 1; r < n; r++ {
			if grid[r][c] == grid[r-1][c] {
				run++
			} else {
				if run >= 5 {
					score += 3 + (run - 5)
				}
				run = 1
			}
		}
		if run >= 5 {
			score += 3 + (run - 5)
		}
	}
	// Rule 2: 2x2 blocks
	for r := 0; r < n-1; r++ {
		for c := 0; c < n-1; c++ {
			v := grid[r][c]
			if grid[r][c+1] == v && grid[r+1][c] == v && grid[r+1][c+1] == v {
				score += 3
			}
		}
	}
	return score
}
