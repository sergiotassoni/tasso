package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

func revCostruisci(t *testing.T, mod func(ctx *model.Context, pag []types.IndirectRef)) []byte {
	orig, err := os.ReadFile("testdata/segnalibri.pdf")
	if err != nil {
		t.Skip()
	}
	ctx, err := api.ReadContext(context.Background(), bytes.NewReader(orig), confBase(""))
	if err != nil {
		t.Fatal(err)
	}
	ctx.EnsurePageCount()
	var pag []types.IndirectRef
	for i := 1; i <= ctx.PageCount; i++ {
		_, r, _, _ := ctx.PageDict(bg, i, false)
		pag = append(pag, *r)
	}
	mod(ctx, pag)
	var out bytes.Buffer
	ctx.Write.Offset = 0
	if err := api.WriteContext(context.Background(), ctx, &out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func revAdd(ctx *model.Context, o types.Object) types.IndirectRef {
	r, _ := ctx.IndRefForNewObject(o)
	return *r
}

func revOscura(t *testing.T, data []byte) []byte {
	img := pngProva(t, 120, 170, false)
	done := make(chan []byte, 1)
	go func() {
		out, err := Oscura(data, "", []PaginaOscurata{{Pagina: 1, Img: img}})
		if err != nil {
			t.Error(err)
		}
		done <- out
	}()
	select {
	case out := <-done:
		return out
	case <-time.After(20 * time.Second):
		t.Fatal("HANG")
	}
	return nil
}

func revAllStrings(t *testing.T, out []byte) string {
	ctx, err := api.ReadContext(context.Background(), bytes.NewReader(out), confBase(""))
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	for _, e := range ctx.XRefTable.Table {
		if e == nil || e.Object == nil {
			continue
		}
		sb.WriteString(e.Object.String())
		if sd, ok := e.Object.(types.StreamDict); ok {
			sd.Decode()
			sb.Write(sd.Content)
		}
	}
	return sb.String()
}

// cycle: item.First = item, item.Next = item
func TestRevCiclo(t *testing.T) {
	data := revCostruisci(t, func(ctx *model.Context, pag []types.IndirectRef) {
		root := types.Dict{"Type": types.Name("Outlines")}
		rr := revAdd(ctx, root)
		it := types.Dict{"Title": types.StringLiteral("SEGRETO"), "Parent": rr, "Dest": types.Array{pag[1], types.Name("Fit")}}
		ir := revAdd(ctx, it)
		it["First"] = ir
		it["Last"] = ir
		it["Next"] = ir
		root["First"] = ir
		root["Last"] = ir
		ctx.RootDict["Outlines"] = rr
	})
	t0 := time.Now()
	revOscura(t, data)
	t.Logf("tempo %v", time.Since(t0))
}

// cycle 2: two items A->B (Next), B.Next=A, each First=other
func TestRevCiclo2(t *testing.T) {
	data := revCostruisci(t, func(ctx *model.Context, pag []types.IndirectRef) {
		root := types.Dict{"Type": types.Name("Outlines")}
		rr := revAdd(ctx, root)
		a := types.Dict{"Title": types.StringLiteral("A"), "Parent": rr, "Dest": types.Array{pag[1], types.Name("Fit")}}
		b := types.Dict{"Title": types.StringLiteral("B"), "Parent": rr, "Dest": types.Array{pag[2], types.Name("Fit")}}
		ar := revAdd(ctx, a)
		br := revAdd(ctx, b)
		a["Next"] = br
		b["Next"] = ar
		a["First"] = br
		b["First"] = ar
		root["First"] = ar
		ctx.RootDict["Outlines"] = rr
	})
	revOscura(t, data)
}

func TestRevNestedNamed(t *testing.T) {
	data := revCostruisci(t, func(ctx *model.Context, pag []types.IndirectRef) {
		root := types.Dict{"Type": types.Name("Outlines")}
		rr := revAdd(ctx, root)
		mk := func(title string, parent types.IndirectRef, extra types.Dict) (types.Dict, types.IndirectRef) {
			d := types.Dict{"Title": types.StringLiteral(title), "Parent": parent}
			for k, v := range extra {
				d[k] = v
			}
			return d, revAdd(ctx, d)
		}
		destArr := revAdd(ctx, types.Array{pag[0], types.Name("Fit")})
		p, pr := mk("Padre pag2", rr, types.Dict{"Dest": types.Array{pag[1], types.Name("Fit")}})
		c1, c1r := mk("FIGLIO_DIRETTO", pr, types.Dict{"Dest": types.Array{pag[0], types.Name("XYZ"), types.Integer(0), types.Integer(0), types.Integer(0)}})
		c2, c2r := mk("FIGLIO_GOTO_IND", pr, types.Dict{"A": types.Dict{"S": types.Name("GoTo"), "D": destArr}})
		c3, c3r := mk("FIGLIO_NOMEOLD", pr, types.Dict{"Dest": types.Name("vecchio")})
		c4, c4r := mk("FIGLIO_NOMESTR", pr, types.Dict{"A": types.Dict{"S": types.Name("GoTo"), "D": types.StringLiteral("nuovo")}})
		c5, c5r := mk("FIGLIO_HEX", pr, types.Dict{"Dest": types.HexLiteral("6e756f766f32")})
		c6, c6r := mk("Tenuto pag3", pr, types.Dict{"Dest": types.Array{pag[2], types.Name("Fit")}})
		c7, c7r := mk("FIGLIO_AIND", pr, types.Dict{"A": revAdd(ctx, types.Dict{"S": types.Name("GoTo"), "D": types.Array{pag[0], types.Name("Fit")}})})
		kids := []types.Dict{c1, c2, c3, c4, c5, c6, c7}
		refs := []types.IndirectRef{c1r, c2r, c3r, c4r, c5r, c6r, c7r}
		for i := range kids {
			if i > 0 {
				kids[i]["Prev"] = refs[i-1]
			}
			if i+1 < len(kids) {
				kids[i]["Next"] = refs[i+1]
			}
		}
		p["First"], p["Last"], p["Count"] = c1r, c7r, types.Integer(7)
		root["First"], root["Last"], root["Count"] = pr, pr, types.Integer(8)
		ctx.RootDict["Outlines"] = rr
		ctx.RootDict["Dests"] = revAdd(ctx, types.Dict{"vecchio": types.Dict{"D": types.Array{pag[0], types.Name("Fit")}}})
		leaf := revAdd(ctx, types.Dict{"Names": types.Array{types.StringLiteral("nuovo"), types.Array{pag[0], types.Name("Fit")}, types.StringLiteral("nuovo2"), revAdd(ctx, types.Array{pag[0], types.Name("Fit")})}})
		ctx.RootDict["Names"] = types.Dict{"Dests": revAdd(ctx, types.Dict{"Kids": types.Array{leaf}})}
	})
	out := revOscura(t, data)
	s := revAllStrings(t, out)
	for _, w := range []string{"FIGLIO_DIRETTO", "FIGLIO_GOTO_IND", "FIGLIO_NOMEOLD", "FIGLIO_NOMESTR", "FIGLIO_HEX", "FIGLIO_AIND"} {
		if strings.Contains(s, w) {
			t.Errorf("leak %s", w)
		}
	}
	for _, w := range []string{"Padre pag2", "Tenuto pag3"} {
		if !strings.Contains(s, w) {
			t.Errorf("perso %s", w)
		}
	}
	bm, err := api.Bookmarks(bg, bytes.NewReader(out), nil)
	t.Logf("%+v %v", bm, err)
}

func TestRevCicloSenzaSegn(t *testing.T) {
	data := revCostruisci(t, func(ctx *model.Context, pag []types.IndirectRef) {
		root := types.Dict{"Type": types.Name("Outlines")}
		rr := revAdd(ctx, root)
		it := types.Dict{"Title": types.StringLiteral("SEGRETO"), "Parent": rr, "Dest": types.Array{pag[1], types.Name("Fit")}}
		ir := revAdd(ctx, it)
		it["First"] = ir
		it["Next"] = ir
		root["First"] = ir
		ctx.RootDict["Outlines"] = rr
	})
	done := make(chan bool, 1)
	go func() {
		ctx, err := apriChiaro(data, "")
		if err != nil {
			t.Error(err)
		}
		togliStruttura(ctx)
		_, err = scrivi(ctx)
		t.Log("scrivi", err)
		done <- true
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("HANG fuori da segnalibriOscurati")
	}
}

func TestRevNamesCiclo(t *testing.T) {
	data := revCostruisci(t, func(ctx *model.Context, pag []types.IndirectRef) {
		root := types.Dict{"Type": types.Name("Outlines")}
		rr := revAdd(ctx, root)
		it := types.Dict{"Title": types.StringLiteral("X"), "Parent": rr, "Dest": types.Array{pag[1], types.Name("Fit")}}
		ir := revAdd(ctx, it)
		root["First"] = ir
		ctx.RootDict["Outlines"] = rr
		n := types.Dict{}
		nr := revAdd(ctx, n)
		n["Kids"] = types.Array{nr, nr, nr}
		ctx.RootDict["Names"] = types.Dict{"Dests": nr}
	})
	revOscura(t, data)
}
