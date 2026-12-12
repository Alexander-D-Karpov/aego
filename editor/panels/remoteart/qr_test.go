package remoteart

import "testing"

func TestEncodeQR(t *testing.T) {
	url := "http://192.168.1.42:17854/#nonce=79adf0439204bd5cd509e33864c0ca99"
	m := encodeQR(url)
	if m.size != 37 || len(m.bits) != 37*37 {
		t.Fatalf("unexpected QR dimensions: %d", m.size)
	}
	// Finder pattern centers must be dark
	if !m.at(3, 3) || !m.at(33, 3) || !m.at(3, 33) {
		t.Fatal("finder pattern centers are not dark")
	}
	// Alignment pattern center at (30, 30) must be dark
	if !m.at(30, 30) {
		t.Fatal("alignment pattern center is not dark")
	}
}
