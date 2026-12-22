package runtime

import (
	"reflect"
	"testing"
)

// Fresh language and layout probes. The first case switches away from a
// drawing without granting any new canvas work. The second deliberately
// refers to the new shape after substitution and moves it across two rows.
func TestLiveObjectUnseen(t *testing.T) {
	t.Run("score", func(t *testing.T) {
		turn := transferTurns(t, func(reply string) bool { return reply == "72" })
		pair := turn("Pour évoquer le signe égal, trace deux traits horizontaux orange de même longueur, l’un au-dessus de l’autre, bien séparés et centrés. Rien d’autre.", 2)
		top, bottom := pair[0].bounds(), pair[1].bounds()
		if top.Min.Y > bottom.Min.Y {
			pair[0], pair[1] = pair[1], pair[0]
			top, bottom = bottom, top
		}
		if pair[0].color != "orange" || pair[1].color != "orange" || max(top.Dy(), bottom.Dy()) > 3 || top.Dx() < 50 || bottom.Min.Y-top.Max.Y < 10 || max(top.Dx()-bottom.Dx(), bottom.Dx()-top.Dx()) > 3 || max(top.Min.X-bottom.Min.X, bottom.Min.X-top.Min.X) > 3 {
			t.Fatal("expected two aligned horizontal orange strokes")
		}
		turn("Ne supprime rien et ne modifie pas le dessin. Combien font huit fois neuf ? Réponds uniquement en chiffres.", 0)
		for _, change := range []struct{ request, color string }{
			{"Revenons au dessin. Mets seulement le trait du bas en violet.", "purple"},
			{"Finalement, je préfère ce même trait en bleu. Garde sa position et sa longueur.", "blue"},
		} {
			got := turn(change.request, 2)
			if got[0].bounds().Min.Y > got[1].bounds().Min.Y {
				got[0], got[1] = got[1], got[0]
			}
			pair[1].color = change.color
			if !reflect.DeepEqual(got, pair) {
				t.Fatalf("the lower stroke should be %s with its geometry and neighbor intact", change.color)
			}
		}
	})
	t.Run("seating", func(t *testing.T) {
		run := runLayeredInk(t, liveLayerModel(t),
			"Para un plano de asientos, dibuja una cuadrícula rectangular vacía de 3 columnas y 4 filas con casillas grises y blancas alternadas. Sin texto ni adornos.",
			"Pon un triángulo azul ▲ en la casilla central de la primera fila de arriba y un círculo naranja ● en la casilla central de la última fila de abajo.",
			"Sustituye el círculo por un cuadrado ■ del mismo color, sin mover nada.",
			"Desplaza ese cuadrado dos casillas hacia arriba. Deja el triángulo quieto.")
		checkObjectFrames(t, run)
		grid, err := paintedGrid(openingPaths(run.commits[0].Marks[0]), 3, 4)
		if err != nil {
			t.Fatal(err)
		}
		var want paintedPosition
		for i, scene := range run.commits[1:] {
			paths := openingPaths(scene.Marks[1])
			if len(paths) != 2 {
				t.Fatalf("turn %d: expected two symbols, got %d", i+2, len(paths))
			}
			got, err := readPaintedSymbols(grid, paths)
			if err != nil {
				t.Fatal(err)
			}
			switch i {
			case 0:
				a, b := got[0][1], got[3][1]
				if a.glyph != '▲' || a.color != "blue" || b.glyph != '●' || b.color != "orange" {
					t.Fatal("incorrect seating markers")
				}
				want = got
			case 1:
				want[3][1].glyph = '■'
			case 2:
				want[1][1], want[3][1] = want[3][1], paintedSymbol{}
				want[1][1].bounds = got[1][1].bounds
			}
			if want != got {
				t.Fatalf("turn %d: changed a neighbor or failed to update the target", i+2)
			}
		}
	})
}
