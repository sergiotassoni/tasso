package fotopulita

// G3-2 (lotto E2): dopo FF D9 non si manda niente (le "foto vive" dei telefoni hanno un video in coda).

import (
	"bytes"
	"image"
	"image/jpeg"
	"testing"
)

func TestE2FineImmagine(t *testing.T) {
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for i := range img.Pix {
		img.Pix[i] = byte(i * 7)
	}
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	orig := buf.Bytes()
	out, err := Pulisci(append(append([]byte{}, orig...), []byte("CODA-VIDEO-NASCOSTA")...), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, orig) {
		t.Fatalf("diverso: %d contro %d", len(out), len(orig))
	}
	if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
		t.Fatal(err)
	}
}
