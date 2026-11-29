package mp4

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

var sps = []byte{0x67, 0x64, 0x00, 0x28, 0xAC, 0xD9, 0x40}
var pps = []byte{0x68, 0xEB, 0xE3, 0xCB}

// fotogrammi finti a 60 fps, un chiave al secondo, con SPS/PPS/AUD nei chiave come fa l'encoder
func finti(sec int) []FotogrammaH264 {
	var f []FotogrammaH264
	for i := 0; i < sec*60; i++ {
		k := i%60 == 0
		var b []byte
		b = append(b, 0, 0, 0, 1, 0x09, 0xF0)
		if k {
			b = append(b, 0, 0, 0, 1)
			b = append(b, sps...)
			b = append(b, 0, 0, 1)
			b = append(b, pps...)
			b = append(b, 0, 0, 0, 1, 0x65, byte(i), byte(i>>8), 1, 2, 3)
		} else {
			b = append(b, 0, 0, 0, 1, 0x41, byte(i), byte(i>>8), 9)
		}
		f = append(f, FotogrammaH264{Tempo: 5*time.Second + time.Duration(i)*time.Second/60, Durata: time.Second / 60, Dati: b, Chiave: k})
	}
	return f
}

func fintoAudio(sec int) [][]byte {
	var a [][]byte
	for i := 0; i < sec*48000/1024; i++ {
		a = append(a, []byte{0x21, byte(i), byte(i >> 8), 0x55})
	}
	return a
}

func TestNAL(t *testing.T) {
	n := NAL([]byte{0, 0, 0, 1, 0x67, 1, 2, 0, 0, 1, 0x68, 3, 0, 0, 0, 1, 0x65, 4})
	if len(n) != 3 || n[0][0] != 0x67 || len(n[0]) != 3 || n[1][0] != 0x68 || n[2][0] != 0x65 {
		t.Fatalf("%x", n)
	}
}

func scriviClip(t *testing.T, sec int) []byte {
	v, err := VideoH264(finti(sec), 1920, 1080)
	if err != nil {
		t.Fatal(err)
	}
	a, err := AudioAAC(fintoAudio(sec), 48000, 2, 160)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := Scrivi(&b, []Traccia{v, a}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestScriviERileggi(t *testing.T) {
	b := scriviClip(t, 10)
	if string(b[4:8]) != "ftyp" || string(b[36:40]) != "moov" {
		t.Fatalf("ordine dei box: %q %q", b[4:8], b[36:40])
	}
	tr, err := Leggi(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if len(tr) != 2 || tr[0].Tipo != "vide" || tr[1].Tipo != "soun" || tr[0].Larg != 1920 || tr[0].Alt != 1080 {
		t.Fatalf("tracce %+v", tr)
	}
	if len(tr[0].Campioni) != 600 {
		t.Fatalf("campioni video %d", len(tr[0].Campioni))
	}
	// il contenuto del fotogramma 61 (non chiave): lunghezza 4 byte + NAL 0x41
	c := tr[0].Campioni[61]
	d := make([]byte, c.Lung)
	bytes.NewReader(b).ReadAt(d, c.Pos)
	if !bytes.Equal(d, []byte{0, 0, 0, 4, 0x41, 61, 0, 9}) || c.Chiave {
		t.Fatalf("fotogramma 61: %x chiave=%v", d, c.Chiave)
	}
	if !tr[0].Campioni[60].Chiave {
		t.Fatal("il 60 è chiave")
	}
	if d := Durata(tr); d < 9900*time.Millisecond || d > 10100*time.Millisecond {
		t.Fatalf("durata %v", d)
	}
	// avcC con SPS e PPS
	if !bytes.Contains(tr[0].Voce, sps) || !bytes.Contains(tr[0].Voce, pps) || !bytes.Contains(tr[1].Voce, []byte("esds")) {
		t.Fatal("descrizioni mancanti")
	}
}

func TestTaglia(t *testing.T) {
	b := scriviClip(t, 30)
	var out bytes.Buffer
	in, fi, err := Taglia(bytes.NewReader(b), int64(len(b)), &out, 6600*time.Millisecond, 23400*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if in != 6*time.Second { // ultimo chiave prima di 6,6 s
		t.Fatalf("inizio %v", in)
	}
	if fi < 23400*time.Millisecond || fi > 23450*time.Millisecond {
		t.Fatalf("fine %v", fi)
	}
	tr, err := Leggi(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if !tr[0].Campioni[0].Chiave || tr[0].Campioni[0].Tempo != 0 {
		t.Fatal("il taglio deve partire da un chiave a tempo 0")
	}
	d := Durata(tr)
	if d < 17*time.Second || d > 17600*time.Millisecond {
		t.Fatalf("durata tagliata %v", d)
	}
	if _, _, err := Taglia(bytes.NewReader(b), int64(len(b)), &out, 5*time.Second, 5*time.Second); err != ErrTaglioVuoto {
		t.Fatalf("atteso ErrTaglioVuoto, %v", err)
	}
}

func TestSenzaSPS(t *testing.T) {
	_, err := VideoH264([]FotogrammaH264{{Dati: []byte{0, 0, 1, 0x41, 1}}}, 10, 10)
	if err != ErrSenzaSPS {
		t.Fatal(err)
	}
}

// Se sul PC ci sono ffmpeg e ffprobe: video H.264 e audio AAC veri, impacchettati da noi,
// devono essere letti e decodificati per intero da un programma esterno.
func TestFfmpegVero(t *testing.T) {
	ff, err1 := exec.LookPath("ffmpeg")
	fp, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		t.Skip("ffmpeg/ffprobe non ci sono")
	}
	dir := t.TempDir()
	h, a := filepath.Join(dir, "v.h264"), filepath.Join(dir, "a.aac")
	if out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=30", "-t", "4", "-c:v", "libx264",
		"-x264-params", "keyint=30:bframes=0:aud=1", "-pix_fmt", "yuv420p", "-f", "h264", h).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg senza libx264: %v %s", err, out)
	}
	if out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-ac", "2", "-t", "4", "-c:a", "aac", "-f", "adts", a).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg senza aac: %v %s", err, out)
	}
	hb, _ := os.ReadFile(h)
	// divido in fotogrammi sui delimitatori (AUD)
	var fr []FotogrammaH264
	var cur []byte
	for _, n := range NAL(hb) {
		if n[0]&0x1F == 9 && len(cur) > 0 {
			fr = append(fr, FotogrammaH264{Dati: cur})
			cur = nil
		}
		cur = append(cur, 0, 0, 0, 1)
		cur = append(cur, n...)
	}
	fr = append(fr, FotogrammaH264{Dati: cur})
	for i := range fr {
		fr[i].Tempo = time.Duration(i) * time.Second / 30
		fr[i].Durata = time.Second / 30
	}
	v, err := VideoH264(fr, 320, 240)
	if err != nil {
		t.Fatal(err)
	}
	ab, _ := os.ReadFile(a)
	var bl [][]byte
	for len(ab) > 7 {
		n := int(ab[3]&3)<<11 | int(ab[4])<<3 | int(ab[5])>>5
		hl := 7
		if ab[1]&1 == 0 {
			hl = 9
		}
		if n < hl || n > len(ab) {
			break
		}
		bl = append(bl, ab[hl:n])
		ab = ab[n:]
	}
	au, err := AudioAAC(bl, 48000, 2, 128)
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "c.mp4")
	var b bytes.Buffer
	if err := Scrivi(&b, []Traccia{v, au}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f, b.Bytes(), 0o644)
	out, err := exec.Command(fp, "-v", "error", "-count_frames", "-show_entries", "stream=codec_name,width,height,nb_read_frames", "-of", "csv=p=0", f).CombinedOutput()
	if err != nil || bytes.Contains(out, []byte("rror")) {
		t.Fatalf("ffprobe: %v %s", err, out)
	}
	if !bytes.Contains(out, []byte("h264,320,240,120")) || !bytes.Contains(out, []byte("aac,")) {
		t.Fatalf("ffprobe: %s", out)
	}
	// anche il taglio deve dare un file che si decodifica senza errori
	var tb bytes.Buffer
	if _, _, err := Taglia(bytes.NewReader(b.Bytes()), int64(b.Len()), &tb, 1500*time.Millisecond, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	g := filepath.Join(dir, "t.mp4")
	os.WriteFile(g, tb.Bytes(), 0o644)
	out, err = exec.Command(ff, "-v", "error", "-i", g, "-f", "null", "-").CombinedOutput()
	if err != nil || len(bytes.TrimSpace(out)) > 0 {
		t.Fatalf("decodifica del taglio: %v %s", err, out)
	}
}
