package motore

import (
	"bytes"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tassocattura/anello"
	"tassocattura/mp4"
)

// AAC finto: un blocco ogni 1024 campioni stereo
type aacFinto struct{ resto int }

func (a *aacFinto) Codifica(p []int16) ([][]byte, error) {
	a.resto += len(p) / 2
	var b [][]byte
	for a.resto >= 1024 {
		a.resto -= 1024
		b = append(b, []byte{0x21, 0x10, 0x04})
	}
	return b, nil
}
func (a *aacFinto) Fine() ([][]byte, error) { return nil, nil }
func (a *aacFinto) Chiudi()                 {}

var sps = []byte{0x67, 0x64, 0x00, 0x28, 0xAC}
var pps = []byte{0x68, 0xEB, 0xE3}

func fotogramma(i int) ([]byte, bool) {
	k := i%60 == 0
	b := []byte{0, 0, 0, 1, 9, 0xF0}
	if k {
		b = append(append(append(b, 0, 0, 0, 1), sps...), 0, 0, 0, 1)
		b = append(append(b, pps...), 0, 0, 0, 1, 0x65, 1, 2)
	} else {
		b = append(b, 0, 0, 0, 1, 0x41, byte(i))
	}
	return b, k
}

func TestSalvaClip(t *testing.T) {
	NuovoAAC = func() (CodificatoreAAC, error) { return &aacFinto{}, nil }
	c := NuovaClip(30*time.Second, 0)
	c.Dimensioni(1280, 720)
	for i := 0; i < 60*60; i++ { // un minuto a 60 fps
		tm := time.Duration(i) * time.Second / 60
		b, k := fotogramma(i)
		c.Video.Aggiungi(anello.Pacchetto{Tempo: tm, Durata: time.Second / 60, Dati: b, Chiave: k})
		if i%6 == 0 { // audio a pezzi di 100 ms
			c.Audio.Aggiungi(anello.Pacchetto{Tempo: tm, Durata: 100 * time.Millisecond, Dati: PCMInByte(make([]int16, 4800*2)), Chiave: true})
		}
	}
	dir := t.TempDir()
	ora := time.Date(2026, 11, 27, 21, 42, 5, 0, time.Local)
	p, err := c.Salva(dir, "Gioco: 1/<prova>", 30*time.Second, ora)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(p) != "Gioco 1prova 2026-11-27 21-42-05.mp4" {
		t.Fatalf("nome %q", filepath.Base(p))
	}
	b, _ := os.ReadFile(p)
	tr, err := mp4.Leggi(bytes.NewReader(b), int64(len(b)))
	if err != nil || len(tr) != 2 {
		t.Fatalf("%v %d", err, len(tr))
	}
	d := mp4.Durata(tr)
	if d < 30*time.Second || d > 31500*time.Millisecond {
		t.Fatalf("durata %v", d)
	}
	// stesso secondo: nome libero
	p2, _ := c.Salva(dir, "Gioco 1prova", 15*time.Second, ora)
	if !strings.HasSuffix(p2, "(2).mp4") {
		t.Fatal(p2)
	}
	if _, err := NuovaClip(time.Second, 0).Salva(dir, "", time.Second, ora); err != ErrNienteInMemoria {
		t.Fatal(err)
	}
	ls, _ := os.ReadDir(dir)
	for _, e := range ls {
		if strings.HasSuffix(e.Name(), ".parziale") {
			t.Fatal("file parziale rimasto")
		}
	}
}

func TestRegistrazione(t *testing.T) {
	NuovoAAC = func() (CodificatoreAAC, error) { return &aacFinto{}, nil }
	dir := t.TempDir()
	r, err := IniziaRegistrazione(dir, 640, 360)
	if err != nil {
		t.Fatal(err)
	}
	for i := 30; i < 30+600; i++ { // parte da un non-chiave: deve aspettare il primo chiave (i=60)
		b, k := fotogramma(i)
		r.Video(time.Duration(i)*time.Second/60, time.Second/60, b, k)
		r.Audio(make([]int16, 800*2))
	}
	p, err := r.Ferma(dir, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	tr, err := mp4.Leggi(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(tr[0].Campioni); n != 570 || !tr[0].Campioni[0].Chiave {
		t.Fatalf("campioni %d", n)
	}
	ls, _ := os.ReadDir(dir)
	if len(ls) != 1 {
		t.Fatalf("file temporaneo rimasto: %d file", len(ls))
	}
	r2, _ := IniziaRegistrazione(dir, 640, 360)
	if _, err := r2.Ferma(dir, "", time.Now()); err != ErrRegistrazioneVuota {
		t.Fatal(err)
	}
}

func TestRicampiona(t *testing.T) {
	// 1 s di seno a 1 kHz, mono 44,1 kHz, a pezzi di 441: deve diventare 48000 campioni stereo continui
	var r Ricampionatore
	var out []float32
	for k := 0; k < 100; k++ {
		in := make([]float32, 441)
		for i := range in {
			in[i] = float32(math.Sin(2 * math.Pi * 1000 * float64(k*441+i) / 44100))
		}
		out = append(out, r.Converti(in, 1, 44100)...)
	}
	n := len(out) / 2
	if n < 47900 || n > 48100 {
		t.Fatalf("campioni %d", n)
	}
	// continuità: nessun salto più grande di quello del seno
	for i := 2; i < len(out); i += 2 {
		if math.Abs(float64(out[i]-out[i-2])) > 0.14 {
			t.Fatalf("salto a %d: %v -> %v", i/2, out[i-2], out[i])
		}
		if out[i] != out[i+1] {
			t.Fatal("mono deve andare uguale su due canali")
		}
	}
}

func TestMescolatore(t *testing.T) {
	var m Mescolatore
	m.Microfono([]float32{0.5, 0.5, 0.5, 0.5})
	o := m.PC([]float32{0.1, 0.1, 0.1, 0.1, 0.1, 0.1})
	if math.Abs(float64(o[0]-0.6)) > 1e-6 || o[4] != 0.1 {
		t.Fatal(o)
	}
	m.Microfono(make([]float32, Freq*Canali)) // troppo: resta al massimo 200 ms
	if len(m.coda) != Freq*Canali/5 {
		t.Fatal(len(m.coda))
	}
	if a := A16([]float32{2, -2, 0.5}); a[0] != 32767 || a[1] != -32767 || a[2] != 16384 {
		t.Fatal(a)
	}
}

// Con ffmpeg: H.264 e AAC veri attraverso il buffer e il salvataggio della clip.
func TestClipConFfmpeg(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg non c'è")
	}
	dir := t.TempDir()
	h := filepath.Join(dir, "v.h264")
	if out, err := exec.Command(ff, "-v", "error", "-f", "lavfi", "-i", "testsrc=size=320x240:rate=30", "-t", "6", "-c:v", "libx264",
		"-x264-params", "keyint=30:bframes=0:aud=1", "-pix_fmt", "yuv420p", "-f", "h264", h).CombinedOutput(); err != nil {
		t.Skipf("%v %s", err, out)
	}
	hb, _ := os.ReadFile(h)
	c := NuovaClip(3*time.Second, 0)
	c.Dimensioni(320, 240)
	var cur []byte
	i := 0
	push := func() {
		_, k := mp4.AVCC(cur)
		c.Video.Aggiungi(anello.Pacchetto{Tempo: time.Duration(i) * time.Second / 30, Durata: time.Second / 30, Dati: cur, Chiave: k})
		i++
	}
	for _, n := range mp4.NAL(hb) {
		if n[0]&0x1F == 9 && len(cur) > 0 {
			push()
			cur = nil
		}
		cur = append(append(cur, 0, 0, 0, 1), n...)
	}
	push()
	NuovoAAC = nil // senza audio: solo video
	p, err := c.Salva(dir, "prova", 3*time.Second, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(ff, "-v", "error", "-i", p, "-f", "null", "-").CombinedOutput()
	if err != nil || len(bytes.TrimSpace(out)) > 0 {
		t.Fatalf("%v %s", err, out)
	}
}
