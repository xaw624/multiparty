package web

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/xaw624/multiparty/internal/conexion"
	"github.com/xaw624/multiparty/internal/espejo"
	"github.com/xaw624/multiparty/internal/pool"
)

func (s *Server) renombrarGrupo(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	nuevo, valido := limpiar(r.FormValue("nombre"), 60)
	if !valido {
		s.responder(w, r, g, uid, aviso{Error: "El nombre del grupo debe tener entre 1 y 60 caracteres."})
		return
	}
	if err := s.store.RenombrarGrupo(r.Context(), g.ID, uid, nuevo); err != nil {
		s.responder(w, r, g, uid, aviso{Error: s.mensajeError(err)})
		return
	}
	g.Nombre = nuevo
	s.responder(w, r, g, uid, aviso{Mensaje: "Nombre del grupo actualizado."})
}

func (s *Server) regenerarCodigoGrupo(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	nuevoCodigo, err := s.store.RegenerarCodigoGrupo(r.Context(), g.ID, uid)
	if err != nil {
		s.responder(w, r, g, uid, aviso{Error: s.mensajeError(err)})
		return
	}
	destino := "/g/" + nuevoCodigo
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", destino)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, destino, http.StatusSeeOther)
}

func (s *Server) salirDeGrupo(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	if err := s.store.SalirDeGrupo(r.Context(), g.ID, uid); err != nil {
		s.responder(w, r, g, uid, aviso{Error: s.mensajeError(err)})
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/")
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) reiniciarVentana(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	if err := s.store.ReiniciarVentana(r.Context(), g.ID, uid); err != nil {
		s.responder(w, r, g, uid, aviso{Error: s.mensajeError(err)})
		return
	}
	a := aviso{Mensaje: "Volviste al inicio del pool."}
	if e, err := s.store.EspejoDe(r.Context(), g.ID, uid); err == nil && s.con.Habilitada(e.Plataforma) {
		syncAviso := s.sincronizar(r.Context(), g, uid, false)
		if syncAviso.Error != "" {
			a.Error = syncAviso.Error
		}
	}
	s.responder(w, r, g, uid, a)
}

// exportarPool crea una playlist independiente con todo el pool completo del
// grupo en la cuenta conectada de Spotify o YouTube Music del usuario.
func (s *Server) exportarPool(w http.ResponseWriter, r *http.Request) {
	p, ok := s.plataformaOAuth(w, r)
	if !ok {
		return
	}
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	titulo := fmt.Sprintf("Multiparty · %s (completa)", g.Nombre)
	desc := fmt.Sprintf("Playlist completa del grupo «%s» generada por Multiparty.", g.Nombre)

	switch p {
	case conexion.Spotify:
		canciones, err := s.store.CancionesDelPool(ctx, g.ID, 100)
		if err != nil {
			s.fallo(w, err)
			return
		}
		if len(canciones) == 0 {
			s.responder(w, r, g, uid, aviso{Error: "El pool todavía está vacío."})
			return
		}
		sp, guardar, err := s.con.Spotify(ctx, uid)
		if err != nil {
			s.responder(w, r, g, uid, aviso{Error: s.mensajePlataforma(ctx, uid, p, err)})
			return
		}
		defer guardar()

		var uris []string
		var faltantes int
		for _, c := range canciones {
			id := c.SpotifyID
			if id == "" {
				emparejado, errE := espejo.EmparejarSpotify(ctx, s.store, sp, pool.CancionEspejo{
					CancionID: c.CancionID, Titulo: c.Titulo, Artista: c.Artista,
					ISRC: c.ISRC, DuracionS: c.DuracionS,
				})
				if errE == nil {
					id = emparejado
				}
			}
			if id != "" {
				uris = append(uris, "spotify:track:"+id)
			} else {
				faltantes++
			}
		}
		if len(uris) == 0 {
			s.responder(w, r, g, uid, aviso{Error: "No se encontró ninguna canción del pool en Spotify."})
			return
		}
		plID, err := sp.CrearPlaylist(ctx, titulo, desc)
		if err != nil {
			s.responder(w, r, g, uid, aviso{Error: s.mensajePlataforma(ctx, uid, p, err)})
			return
		}
		if err := sp.Reemplazar(ctx, plID, uris); err != nil {
			s.responder(w, r, g, uid, aviso{Error: s.mensajePlataforma(ctx, uid, p, err)})
			return
		}
		msg := fmt.Sprintf("Playlist completa creada en Spotify (%d canciones).", len(uris))
		if faltantes > 0 {
			msg += fmt.Sprintf(" %d no se encontraron en Spotify.", faltantes)
		}
		s.responder(w, r, g, uid, aviso{Mensaje: msg})

	case conexion.YouTube:
		canciones, err := s.store.CancionesDelPool(ctx, g.ID, 50)
		if err != nil {
			s.fallo(w, err)
			return
		}
		if len(canciones) == 0 {
			s.responder(w, r, g, uid, aviso{Error: "El pool todavía está vacío."})
			return
		}
		yt, guardar, err := s.con.YouTube(ctx, uid)
		if err != nil {
			s.responder(w, r, g, uid, aviso{Error: s.mensajePlataforma(ctx, uid, p, err)})
			return
		}
		defer guardar()

		var vids []string
		var faltantes int
		busquedas := 0
		for _, c := range canciones {
			id := c.YouTubeID
			if id == "" && busquedas < 10 {
				busquedas++
				emparejado, errE := espejo.EmparejarYouTube(ctx, s.store, yt, pool.CancionEspejo{
					CancionID: c.CancionID, Titulo: c.Titulo, Artista: c.Artista,
					ISRC: c.ISRC, DuracionS: c.DuracionS,
				})
				if errE == nil {
					id = emparejado
				}
			}
			if id != "" {
				vids = append(vids, id)
			} else {
				faltantes++
			}
		}
		if len(vids) == 0 {
			s.responder(w, r, g, uid, aviso{Error: "No se encontró ninguna canción del pool en YouTube."})
			return
		}
		plID, err := yt.CrearPlaylist(ctx, titulo, desc)
		if err != nil {
			s.responder(w, r, g, uid, aviso{Error: s.mensajePlataforma(ctx, uid, p, err)})
			return
		}
		agregadas := 0
		for _, vid := range vids {
			if _, err := yt.AgregarItem(ctx, plID, vid); err != nil {
				if agregadas > 0 {
					s.responder(w, r, g, uid, aviso{
						Mensaje: fmt.Sprintf("Se exportaron %d canciones a YouTube Music antes de detenerse.", agregadas),
						Error:   s.mensajePlataforma(ctx, uid, p, err),
					})
					return
				}
				s.responder(w, r, g, uid, aviso{Error: s.mensajePlataforma(ctx, uid, p, err)})
				return
			}
			agregadas++
		}
		msg := fmt.Sprintf("Playlist completa creada en YouTube Music (%d canciones).", agregadas)
		if faltantes > 0 {
			msg += fmt.Sprintf(" %d quedaron sin emparejar.", faltantes)
		}
		s.responder(w, r, g, uid, aviso{Mensaje: msg})
	}
}
