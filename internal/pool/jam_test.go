package pool

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xaw624/multiparty/internal/db"
)

func TestJamColaYControles(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(filepath.Join(t.TempDir(), "jam.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(ctx, database); err != nil {
		t.Fatal(err)
	}
	st := NewStore(database)

	ana, _ := st.CrearUsuario(ctx, "Ana")
	beto, _ := st.CrearUsuario(ctx, "Beto")
	g, _ := st.CrearGrupo(ctx, "Viernes", ana)
	_ = st.Unirse(ctx, g.ID, beto)

	c1 := CancionResuelta{
		Titulo: "Uno", Artista: "A", DuracionMS: 180_000,
		Enlaces: []Enlace{
			{Plataforma: "youtube", TrackID: "yt1", URL: "https://youtu.be/yt1", Confianza: Directo},
			{Plataforma: "songlink", URL: "https://song.link/y/yt1", Confianza: Directo},
		},
	}
	c2 := CancionResuelta{
		Titulo: "Dos", Artista: "B", DuracionMS: 200_000,
		Enlaces: []Enlace{
			{Plataforma: "spotify", TrackID: "sp2", URL: "https://open.spotify.com/track/sp2", Confianza: Directo},
		},
	}

	// Agregar primera canción arranca la Jam automáticamente.
	id1, err := st.JamAgregarCancion(ctx, g.ID, ana, c1)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := st.JamAgregarCancion(ctx, g.ID, beto, c2)
	if err != nil {
		t.Fatal(err)
	}

	est, err := st.EstadoJam(ctx, g.ID, ana)
	if err != nil {
		t.Fatal(err)
	}
	if !est.Sonando || est.Actual == nil || est.Actual.ID != id1 || est.Actual.YouTubeID != "yt1" {
		t.Fatalf("estado inicial inesperado: %+v", est)
	}
	if len(est.Cola) != 1 || est.Cola[0].ID != id2 || est.Cola[0].SpotifyID != "sp2" {
		t.Fatalf("cola inicial inesperada: %+v", est.Cola)
	}

	// Seek y pausa.
	if err := st.JamControl(ctx, g.ID, beto, "seek", 45_000, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := st.JamControl(ctx, g.ID, beto, "pause", 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	est, _ = st.EstadoJam(ctx, g.ID, ana)
	if est.Sonando || est.PosicionEn(time.Now().UTC()) < 45_000 {
		t.Errorf("tras seek+pause: sonando=%v pos=%d", est.Sonando, est.PosicionMS)
	}

	// Siguiente idempotente: esperadoID incorrecto no avanza.
	if err := st.JamControl(ctx, g.ID, ana, "siguiente", 0, 0, 99999); err != nil {
		t.Fatal(err)
	}
	est, _ = st.EstadoJam(ctx, g.ID, ana)
	if est.Actual == nil || est.Actual.ID != id1 {
		t.Fatalf("no debió avanzar con esperadoID distinto")
	}

	// Siguiente con esperadoID correcto avanza a id2.
	if err := st.JamControl(ctx, g.ID, ana, "siguiente", 0, 0, id1); err != nil {
		t.Fatal(err)
	}
	est, _ = st.EstadoJam(ctx, g.ID, ana)
	if !est.Sonando || est.Actual == nil || est.Actual.ID != id2 {
		t.Fatalf("debió avanzar a id2: %+v", est)
	}
	if len(est.Historial) != 1 || est.Historial[0].ID != id1 {
		t.Errorf("historial = %+v", est.Historial)
	}

	// Cargar desde el pool agrega canciones nuevas sin duplicar las activas.
	c3 := CancionResuelta{
		Titulo: "Del Pool", Artista: "C",
		Enlaces: []Enlace{{Plataforma: "youtube", TrackID: "yt3", URL: "https://youtu.be/yt3", Confianza: Directo}},
	}
	if err := st.AgregarCancion(ctx, g.ID, ana, c2, Suelta); err != nil {
		t.Fatal(err)
	}
	if err := st.AgregarCancion(ctx, g.ID, beto, c3, Suelta); err != nil {
		t.Fatal(err)
	}
	n, err := st.JamCargarDesdePool(ctx, g.ID, ana, 20)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("agregadas del pool = %d, quiere 1 (c2 ya está sonando)", n)
	}
}
