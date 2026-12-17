package web

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/xaw624/multiparty/internal/conexion"
	"github.com/xaw624/multiparty/internal/pool"
	"github.com/xaw624/multiparty/internal/resolver"
)

// buscadorPublico es la interfaz opcional que implementa *resolver.Resolver
// para buscar canciones sin clave y leer playlists públicas de Deezer.
type buscadorPublico interface {
	BuscarPaginado(ctx context.Context, consulta string, limite, offset int) ([]resolver.ResultadoBusqueda, bool, error)
	PlaylistDeezer(ctx context.Context, playlistID string, max int) ([]pool.CancionResuelta, error)
}

const tamPaginaBusqueda = 5

type resultadoBusquedaJSON struct {
	Titulo     string `json:"titulo"`
	Artista    string `json:"artista"`
	DuracionS  int    `json:"duracion_s"`
	Portada    string `json:"portada"`
	URL        string `json:"url"`
	Plataforma string `json:"plataforma"`
}

// buscarCanciones busca canciones por nombre en YouTube, Spotify o Universal
// (Deezer público sin cuota) para agregarlas con un clic al pool o a la Jam.
func (s *Server) buscarCanciones(w http.ResponseWriter, r *http.Request) {
	_, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Escribe el nombre de una canción o artista."})
		return
	}
	if len(q) > 120 {
		q = q[:120]
	}

	fuente := strings.TrimSpace(r.URL.Query().Get("fuente"))
	if fuente == "" || fuente == "auto" {
		fuente = s.fuenteBusquedaPorDefecto(r.Context(), uid)
	}
	pagina, _ := strconv.Atoi(r.URL.Query().Get("pagina"))
	if pagina < 1 {
		pagina = 1
	}
	if pagina > 10 {
		pagina = 10
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	var resultados []resultadoBusquedaJSON
	var hayMas bool
	var err error

	switch fuente {
	case "youtube":
		resultados, hayMas, err = s.buscarEnYouTube(ctx, uid, q, pagina)
	case "spotify":
		resultados, hayMas, err = s.buscarEnSpotify(ctx, uid, q, pagina)
	case "universal":
		resultados, hayMas, err = s.buscarUniversal(ctx, q, pagina)
	default:
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Fuente de búsqueda desconocida."})
		return
	}

	if err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"fuente":     fuente,
		"pagina":     pagina,
		"hay_mas":    hayMas,
		"resultados": resultados,
	})
}

func (s *Server) fuenteBusquedaPorDefecto(ctx context.Context, uid int64) string {
	if s.con.Habilitada(conexion.Spotify) {
		if _, err := s.store.CuentaDe(ctx, uid, conexion.Spotify); err == nil {
			return "spotify"
		}
	}
	return "universal"
}

func (s *Server) buscarEnYouTube(ctx context.Context, uid int64, q string, pagina int) ([]resultadoBusquedaJSON, bool, error) {
	if !s.con.Habilitada(conexion.YouTube) {
		return nil, false, errors.New("YouTube no está configurado en el servidor.")
	}
	ytUID := uid
	if _, err := s.store.CuentaDe(ctx, uid, conexion.YouTube); err != nil {
		otro, ok, errA := s.store.AlgunaCuenta(ctx, conexion.YouTube)
		if errA != nil || !ok {
			return nil, false, errors.New("Conecta una cuenta de YouTube para buscar en YouTube (o usa la búsqueda Universal).")
		}
		ytUID = otro
	}
	yt, guardar, err := s.con.YouTube(ctx, ytUID)
	if err != nil {
		return nil, false, errors.New(s.mensajePlataforma(ctx, ytUID, conexion.YouTube, err))
	}
	defer guardar()

	if pagina > 3 {
		return []resultadoBusquedaJSON{}, false, nil
	}
	videos, err := yt.Buscar(ctx, q, 15)
	if err != nil {
		return nil, false, errors.New(s.mensajePlataforma(ctx, ytUID, conexion.YouTube, err))
	}
	todos := make([]resultadoBusquedaJSON, 0, len(videos))
	for _, v := range videos {
		if v.ID == "" {
			continue
		}
		todos = append(todos, resultadoBusquedaJSON{
			Titulo:     v.Titulo,
			Artista:    strings.TrimSuffix(v.Canal, " - Topic"),
			Portada:    "https://i.ytimg.com/vi/" + v.ID + "/mqdefault.jpg",
			URL:        "https://music.youtube.com/watch?v=" + v.ID,
			Plataforma: "youtube",
		})
	}
	inicio := (pagina - 1) * tamPaginaBusqueda
	if inicio >= len(todos) {
		return []resultadoBusquedaJSON{}, false, nil
	}
	fin := inicio + tamPaginaBusqueda
	hayMas := fin < len(todos)
	if fin > len(todos) {
		fin = len(todos)
	}
	return todos[inicio:fin], hayMas, nil
}

func (s *Server) buscarEnSpotify(ctx context.Context, uid int64, q string, pagina int) ([]resultadoBusquedaJSON, bool, error) {
	if !s.con.Habilitada(conexion.Spotify) {
		return nil, false, errors.New("Spotify no está configurado en el servidor.")
	}
	spUID := uid
	if _, err := s.store.CuentaDe(ctx, uid, conexion.Spotify); err != nil {
		otro, ok, errA := s.store.AlgunaCuenta(ctx, conexion.Spotify)
		if errA != nil || !ok {
			return nil, false, errors.New("Conecta una cuenta de Spotify para buscar en Spotify (o usa la búsqueda Universal).")
		}
		spUID = otro
	}
	sp, guardar, err := s.con.Spotify(ctx, spUID)
	if err != nil {
		return nil, false, errors.New(s.mensajePlataforma(ctx, spUID, conexion.Spotify, err))
	}
	defer guardar()

	offset := (pagina - 1) * tamPaginaBusqueda
	tracks, hayMas, err := sp.BuscarPaginado(ctx, q, tamPaginaBusqueda, offset)
	if err != nil {
		return nil, false, errors.New(s.mensajePlataforma(ctx, spUID, conexion.Spotify, err))
	}
	out := make([]resultadoBusquedaJSON, 0, len(tracks))
	for _, t := range tracks {
		out = append(out, resultadoBusquedaJSON{
			Titulo:     t.Titulo,
			Artista:    t.Artista,
			DuracionS:  t.DuracionS,
			Portada:    t.Portada,
			URL:        t.URL(),
			Plataforma: "spotify",
		})
	}
	return out, hayMas, nil
}

func (s *Server) buscarUniversal(ctx context.Context, q string, pagina int) ([]resultadoBusquedaJSON, bool, error) {
	b, ok := s.resolver.(buscadorPublico)
	if !ok {
		return nil, false, errors.New("El buscador universal no está disponible.")
	}
	offset := (pagina - 1) * tamPaginaBusqueda
	lista, hayMas, err := b.BuscarPaginado(ctx, q, tamPaginaBusqueda, offset)
	if err != nil {
		return nil, false, errors.New("No se pudo buscar en este momento. Intenta de nuevo.")
	}
	out := make([]resultadoBusquedaJSON, 0, len(lista))
	for _, r := range lista {
		out = append(out, resultadoBusquedaJSON{
			Titulo:     r.Titulo,
			Artista:    r.Artista,
			DuracionS:  r.DuracionS,
			Portada:    r.PortadaURL,
			URL:        r.URL,
			Plataforma: r.Plataforma,
		})
	}
	return out, hayMas, nil
}

// importarPorLink importa hasta maxImportar canciones desde el link de una
// playlist pública (YouTube, Spotify o Deezer), con opción de mezclarlas.
func (s *Server) importarPorLink(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	enlace := strings.TrimSpace(r.FormValue("enlace"))
	mezclar := r.FormValue("mezclar") == "1" || r.FormValue("mezclar") == "on"
	a := s.ejecutarImportacionLink(r.Context(), g, uid, enlace, mezclar)
	s.responder(w, r, g, uid, a)
}

func (s *Server) ejecutarImportacionLink(ctx context.Context, g pool.Grupo, uid int64, enlace string, mezclar bool) aviso {
	plat, plID, ok := resolver.IdentificarPlaylist(enlace)
	if !ok {
		return aviso{Error: "Pega el link de una playlist de YouTube, YouTube Music, Spotify o Deezer.", Enlace: enlace}
	}

	ctxImp, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	var canciones []pool.CancionResuelta
	var errs []error

	switch plat {
	case "youtube":
		if !s.con.Habilitada(conexion.YouTube) {
			return aviso{Error: "YouTube no está habilitado en el servidor para leer playlists.", Enlace: enlace}
		}
		ytUID := uid
		if _, err := s.store.CuentaDe(ctxImp, uid, conexion.YouTube); err != nil {
			otro, okA, errA := s.store.AlgunaCuenta(ctxImp, conexion.YouTube)
			if errA != nil || !okA {
				return aviso{Error: "Conecta primero tu cuenta de YouTube para importar playlists de YouTube.", Enlace: enlace}
			}
			ytUID = otro
		}
		yt, guardar, err := s.con.YouTube(ctxImp, ytUID)
		if err != nil {
			return aviso{Error: s.mensajePlataforma(ctxImp, ytUID, conexion.YouTube, err), Enlace: enlace}
		}
		defer guardar()
		vs, err := yt.ItemsDePlaylist(ctxImp, plID, maxImportar)
		if err != nil {
			return aviso{Error: s.mensajePlataforma(ctxImp, ytUID, conexion.YouTube, err), Enlace: enlace}
		}
		if len(vs) == 0 {
			return aviso{Error: "No encontré canciones en esa playlist de YouTube (revisa que sea pública o no listada).", Enlace: enlace}
		}
		ids := make([]string, 0, len(vs))
		for _, v := range vs {
			ids = append(ids, v.ID)
		}
		if mezclar {
			rand.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
		}
		canciones, errs = s.resolverEnParalelo(ctxImp, ids, "https://music.youtube.com/watch?v=")

	case "spotify":
		if !s.con.Habilitada(conexion.Spotify) {
			return aviso{Error: "Spotify no está habilitado todavía en el servidor. Conecta Spotify para importar playlists de Spotify.", Enlace: enlace}
		}
		spUID := uid
		if _, err := s.store.CuentaDe(ctxImp, uid, conexion.Spotify); err != nil {
			otro, okA, errA := s.store.AlgunaCuenta(ctxImp, conexion.Spotify)
			if errA != nil || !okA {
				return aviso{Error: "Conecta primero tu cuenta de Spotify para importar playlists de Spotify.", Enlace: enlace}
			}
			spUID = otro
		}
		sp, guardar, err := s.con.Spotify(ctxImp, spUID)
		if err != nil {
			return aviso{Error: s.mensajePlataforma(ctxImp, spUID, conexion.Spotify, err), Enlace: enlace}
		}
		defer guardar()
		ts, err := sp.ItemsDePlaylist(ctxImp, plID, maxImportar)
		if err != nil {
			return aviso{Error: s.mensajePlataforma(ctxImp, spUID, conexion.Spotify, err), Enlace: enlace}
		}
		if len(ts) == 0 {
			return aviso{Error: "No encontré canciones en esa playlist de Spotify.", Enlace: enlace}
		}
		if mezclar {
			rand.Shuffle(len(ts), func(i, j int) { ts[i], ts[j] = ts[j], ts[i] })
		}
		canciones = make([]pool.CancionResuelta, 0, len(ts))
		errs = make([]error, 0, len(ts))
		for _, t := range ts {
			canciones = append(canciones, pool.CancionResuelta{
				ISRC: t.ISRC, Titulo: t.Titulo, Artista: t.Artista, PortadaURL: t.Portada,
				DuracionMS: t.DuracionS * 1000,
				Enlaces: []pool.Enlace{
					{Plataforma: "spotify", TrackID: t.ID, URL: t.URL(), Confianza: pool.Directo},
					{Plataforma: "songlink", URL: "https://song.link/" + t.URL(), Confianza: pool.Directo},
				},
			})
			errs = append(errs, nil)
		}

	case "deezer":
		b, okB := s.resolver.(buscadorPublico)
		if !okB {
			return aviso{Error: "No se pudo leer esa playlist de Deezer.", Enlace: enlace}
		}
		lista, err := b.PlaylistDeezer(ctxImp, plID, maxImportar)
		if err != nil || len(lista) == 0 {
			return aviso{Error: "No encontré canciones en esa playlist de Deezer.", Enlace: enlace}
		}
		if mezclar {
			rand.Shuffle(len(lista), func(i, j int) { lista[i], lista[j] = lista[j], lista[i] })
		}
		canciones = lista
		errs = make([]error, len(lista))
	}

	var importadas, repetidas, fallidas int
	for i := range canciones {
		err := errs[i]
		if err == nil {
			err = s.store.AgregarCancion(ctx, g.ID, uid, canciones[i], pool.Importada)
		}
		var dup pool.ErrDuplicada
		switch {
		case err == nil:
			importadas++
		case errors.As(err, &dup):
			repetidas++
		default:
			fallidas++
		}
	}
	if importadas == 0 && repetidas == 0 {
		return aviso{Error: "No se pudo importar ninguna canción de esa playlist.", Enlace: enlace}
	}
	msg := resumenImportacionTexto(importadas, repetidas, fallidas)
	if mezclar && importadas > 1 {
		msg += " (orden mezclado)"
	}
	return aviso{Mensaje: msg}
}

func resumenImportacionTexto(imp, rep, fal int) string {
	var p []string
	if imp == 1 {
		p = append(p, "1 canción agregada")
	} else if imp > 1 {
		p = append(p, fmt.Sprintf("%d canciones agregadas", imp))
	}
	if rep == 1 {
		p = append(p, "1 ya estaba")
	} else if rep > 1 {
		p = append(p, fmt.Sprintf("%d ya estaban", rep))
	}
	if fal == 1 {
		p = append(p, "1 no se encontró")
	} else if fal > 1 {
		p = append(p, fmt.Sprintf("%d no se encontraron", fal))
	}
	if len(p) == 0 {
		return "No se importó ninguna canción."
	}
	return "Playlist importada: " + strings.Join(p, ", ") + "."
}
