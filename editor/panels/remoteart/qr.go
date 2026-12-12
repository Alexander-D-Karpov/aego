package remoteart

// qrMatrix holds a Version 5-L QR code (37x37 modules).
type qrMatrix struct {
	size int
	bits []bool
}

func (m *qrMatrix) at(x, y int) bool {
	return m.bits[y*m.size+x]
}

// encodeQR encodes up to 106 bytes into a standard ISO/IEC 18004 Version 5-L QR code.
func encodeQR(text string) *qrMatrix {
	const (
		size     = 37
		dataCode = 108
		ecCode   = 26
	)
	raw := []byte(text)
	if len(raw) > dataCode-2 {
		return nil
	}

	// 1. Build bit stream: Byte mode (0100) + 8-bit length + payload + terminator + pad bytes.
	var bits []byte
	pushBits := func(val, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, byte((val>>i)&1))
		}
	}
	pushBits(0b0100, 4)
	pushBits(len(raw), 8)
	for _, b := range raw {
		pushBits(int(b), 8)
	}
	for range 4 {
		if len(bits) >= dataCode*8 {
			break
		}
		bits = append(bits, 0)
	}
	for len(bits)%8 != 0 {
		bits = append(bits, 0)
	}
	data := make([]byte, 0, dataCode)
	for i := 0; i < len(bits); i += 8 {
		var b byte
		for j := range 8 {
			b = (b << 1) | bits[i+j]
		}
		data = append(data, b)
	}
	pad := [2]byte{0xEC, 0x11}
	for i := 0; len(data) < dataCode; i++ {
		data = append(data, pad[i&1])
	}

	// 2. Reed-Solomon EC codewords over GF(256) with primitive polynomial 0x11D.
	ec := rsEncode(data, ecCode)
	codewords := append(data, ec...)

	// 3. Place function patterns.
	grid := make([]bool, size*size)
	funcMask := make([]bool, size*size)
	setFunc := func(x, y int, dark bool) {
		if x >= 0 && y >= 0 && x < size && y < size {
			grid[y*size+x] = dark
			funcMask[y*size+x] = true
		}
	}

	drawFinder := func(cx, cy int) {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				adx, ady := dx, dy
				if adx < 0 {
					adx = -adx
				}
				if ady < 0 {
					ady = -ady
				}
				dist := max(adx, ady)
				dark := dist <= 3 && (dist != 2)
				setFunc(cx+dx, cy+dy, dark)
			}
		}
	}
	drawFinder(3, 3)
	drawFinder(size-4, 3)
	drawFinder(3, size-4)

	// Alignment pattern for Version 5 is at (30, 30).
	for dy := -2; dy <= 2; dy++ {
		for dx := -2; dx <= 2; dx++ {
			adx, ady := dx, dy
			if adx < 0 {
				adx = -adx
			}
			if ady < 0 {
				ady = -ady
			}
			dist := max(adx, ady)
			setFunc(30+dx, 30+dy, dist != 1)
		}
	}

	// Timing patterns.
	for i := 8; i < size-8; i++ {
		dark := i%2 == 0
		setFunc(i, 6, dark)
		setFunc(6, i, dark)
	}

	// Reserve format info areas and dark module.
	for i := range 9 {
		if !funcMask[8*size+i] {
			funcMask[8*size+i] = true
		}
		if !funcMask[i*size+8] {
			funcMask[i*size+8] = true
		}
	}
	for i := size - 8; i < size; i++ {
		funcMask[8*size+i] = true
		funcMask[i*size+8] = true
	}
	setFunc(8, size-8, true) // Dark module

	// 4. Place data + EC bits in zigzag columns with Mask 0 ((x+y)%2 == 0).
	bitIdx := 0
	totalBits := len(codewords) * 8
	upward := true
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for step := range size {
			y := step
			if upward {
				y = size - 1 - step
			}
			for dx := range 2 {
				x := right - dx
				if funcMask[y*size+x] {
					continue
				}
				var dark bool
				if bitIdx < totalBits {
					dark = ((codewords[bitIdx>>3] >> uint(7-(bitIdx&7))) & 1) != 0
					bitIdx++
				}
				if (x+y)%2 == 0 { // Mask 0
					dark = !dark
				}
				grid[y*size+x] = dark
			}
		}
		upward = !upward
	}

	// 5. Write format info for EC Level L (01) + Mask 0 (000) -> 0x77C4.
	const formatBits = 0x77C4
	for i := range 6 {
		grid[8*size+i] = ((formatBits >> uint(14-i)) & 1) != 0
	}
	grid[8*size+7] = ((formatBits >> 8) & 1) != 0
	grid[8*size+8] = ((formatBits >> 7) & 1) != 0
	grid[7*size+8] = ((formatBits >> 6) & 1) != 0
	for i := range 6 {
		grid[(5-i)*size+8] = ((formatBits >> uint(5-i)) & 1) != 0
	}
	for i := range 8 {
		grid[8*size+(size-1-i)] = ((formatBits >> uint(i)) & 1) != 0
	}
	for i := range 7 {
		grid[(size-7+i)*size+8] = ((formatBits >> uint(14-i)) & 1) != 0
	}

	return &qrMatrix{size: size, bits: grid}
}

func gfMul(a, b byte) byte {
	var res byte
	for range 8 {
		if b&1 != 0 {
			res ^= a
		}
		hi := a & 0x80
		a <<= 1
		if hi != 0 {
			a ^= 0x1D
		}
		b >>= 1
	}
	return res
}

func rsGenerator(degree int) []byte {
	gen := []byte{1}
	root := byte(1)
	for range degree {
		next := make([]byte, len(gen)+1)
		for j := range gen {
			next[j] ^= gen[j]
			next[j+1] ^= gfMul(gen[j], root)
		}
		gen = next
		root = gfMul(root, 2)
	}
	return gen
}

func rsEncode(data []byte, ecLen int) []byte {
	gen := rsGenerator(ecLen)
	rem := make([]byte, ecLen)
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[ecLen-1] = 0
		for i := range ecLen {
			rem[i] ^= gfMul(gen[i+1], factor)
		}
	}
	return rem
}
