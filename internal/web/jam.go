package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xaw624/multiparty/internal/conexion"
	"github.com/xaw624/multiparty/internal/espejo"
	"github.com/xaw624/multiparty/internal/pool"
	"github.com/xaw624/multiparty/internal/resolver"
	"github.com/xaw624/multiparty/internal/spotify"
)

type jamEvento struct {
	tipo  string // "estado" | "reaccion"
	datos []byte
}

type jamSub struct {
	uid    int64
	nombre string
	ch     chan jamEvento
}

// jamHub coordina las conexiones SSE, presencia y reacciones de cada sala Jam.
type jamHub struct {
	mu    sync.Mutex
	salas map[int64]map[*jamSub]struct{}
}

func nuevoJamHub() *jamHub {
	return &jamHub{salas: map[int64]map[*jamSub]struct{}{}}
}

func (h *jamHub) suscribir(grupoID, uid int64, nombre string) (*jamSub, func()) {
	sub := &jamSub{uid: uid, nombre: nombre, ch: make(chan jamEvento, 8)}
	h.mu.Lock()
	if h.salas[grupoID] == nil {
		h.salas[grupoID] = map[*jamSub]struct{}{}
	}
	h.salas[grupoID][sub] = struct{}{}
	h.mu.Unlock()
	h.notificar(grupoID)

	cancelar := func() {
		h.mu.Lock()
		if subs := h.salas[grupoID]; subs != nil {
			delete(subs, sub)
			if len(subs) == 0 {
				delete(h.salas, grupoID)
			}
		}
		h.mu.Unlock()
		h.notificar(grupoID)
	}
	return sub, cancelar
}

func (h *jamHub) notificar(grupoID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ev := jamEvento{tipo: "estado"}
	for sub := range h.salas[grupoID] {
		select {
		case sub.ch <- ev:
		default:
		}
	}
}

func (h *jamHub) enviarReaccion(grupoID int64, usuario, emoji string) {
	b, err := json.Marshal(map[string]string{"usuario": usuario, "emoji": emoji})
	if err != nil {
		return
	}
	ev := jamEvento{tipo: "reaccion", datos: b}
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.salas[grupoID] {
		select {
		case sub.ch <- ev:
		default:
		}
	}
}

func (h *jamHub) oyentesInfo(grupoID int64) (int, []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	subs := h.salas[grupoID]
	if len(subs) == 0 {
		return 0, []string{}
	}
	vistos := map[int64]string{}
	for sub := range subs {
		vistos[sub.uid] = sub.nombre
	}
	nombres := make([]string, 0, len(vistos))
	for _, n := range vistos {
		if n != "" {
			nombres = append(nombres, n)
		}
	}
	sort.Strings(nombres)
	return len(subs), nombres
}

type jamItemJSON struct {
	ID          int64  `json:"id"`
	CancionID   int64  `json:"cancion_id"`
	Titulo      string `json:"titulo"`
	Artista     string `json:"artista"`
	DuracionMS  int    `json:"duracion_ms"`
	PortadaURL  string `json:"portada_url"`
	AgregadaPor string `json:"agregada_por"`
	YouTubeID   string `json:"youtube_id"`
	SpotifyID   string `json:"spotify_id"`
	LinkURL     string `json:"link_url"`
}

type jamPayload struct {
	Sonando        bool          `json:"sonando"`
	AutoPool       bool          `json:"auto_pool"`
	PosicionMS     int           `json:"posicion_ms"`
	ServidorMS     int64         `json:"servidor_ms"`
	ActualizadoPor string        `json:"actualizado_por"`
	Oyentes        int           `json:"oyentes"`
	OyentesLista   []string      `json:"oyentes_lista"`
	Actual         *jamItemJSON  `json:"actual"`
	Cola           []jamItemJSON `json:"cola"`
	Historial      []jamItemJSON `json:"historial"`
}

type datosJam struct {
	Sesion            sesionVista
	Grupo             pool.Grupo
	EstadoJSON        string
	SpotifyConectado  bool
	SpotifyDisponible bool
	YouTubeDisponible bool
}

func aJamItemJSON(it pool.JamItem) jamItemJSON {
	return jamItemJSON{
		ID:          it.ID,
		CancionID:   it.CancionID,
		Titulo:      it.Titulo,
		Artista:     it.Artista,
		DuracionMS:  it.DuracionMS,
		PortadaURL:  it.PortadaURL,
		AgregadaPor: it.AgregadaPor,
		YouTubeID:   it.YouTubeID,
		SpotifyID:   it.SpotifyID,
		LinkURL:     it.LinkURL,
	}
}

func (s *Server) construirJamPayload(ctx context.Context, grupoID, usuarioID int64) (jamPayload, error) {
	est, err := s.store.EstadoJam(ctx, grupoID, usuarioID)
	if err != nil {
		return jamPayload{}, err
	}
	ahora := time.Now().UTC()
	oyentes, lista := s.jam.oyentesInfo(grupoID)
	p := jamPayload{
		Sonando:        est.Sonando,
		AutoPool:       est.AutoPool,
		PosicionMS:     est.PosicionEn(ahora),
		ServidorMS:     ahora.UnixMilli(),
		ActualizadoPor: est.ActualizadoPor,
		Oyentes:        oyentes,
		OyentesLista:   lista,
		Cola:           make([]jamItemJSON, 0, len(est.Cola)),
		Historial:      make([]jamItemJSON, 0, len(est.Historial)),
	}
	if est.Actual != nil {
		a := aJamItemJSON(*est.Actual)
		p.Actual = &a
	}
	for _, it := range est.Cola {
		p.Cola = append(p.Cola, aJamItemJSON(it))
	}
	for _, it := range est.Historial {
		p.Historial = append(p.Historial, aJamItemJSON(it))
	}
	return p, nil
}

func (s *Server) jamVer(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	payload, err := s.construirJamPayload(r.Context(), g.ID, uid)
	if err != nil {
		s.fallo(w, err)
		return
	}
	b, err := json.Marshal(payload)
	if err != nil {
		s.fallo(w, err)
		return
	}
	spConectado := false
	if s.con.Habilitada(conexion.Spotify) {
		if c, err := s.store.CuentaDe(r.Context(), uid, conexion.Spotify); err == nil &&
			(len(c.AccessCifrado) > 0 || len(c.RefreshCifrado) > 0) {
			spConectado = true
		}
	}
	s.render(w, "jam.html", datosJam{
		Sesion:            s.sesionActual(r),
		Grupo:             g,
		EstadoJSON:        string(b),
		SpotifyConectado:  spConectado,
		SpotifyDisponible: s.con.Habilitada(conexion.Spotify),
		YouTubeDisponible: s.con.Habilitada(conexion.YouTube),
	})
}

func (s *Server) jamEventos(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming no soportado.", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	nombre, _ := s.store.NombreUsuario(r.Context(), uid)
	sub, cancelar := s.jam.suscribir(g.ID, uid, nombre)
	defer cancelar()

	enviar := func() bool {
		payload, err := s.construirJamPayload(r.Context(), g.ID, uid)
		if err != nil {
			return false
		}
		b, err := json.Marshal(payload)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: estado\ndata: %s\n\n", b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !enviar() {
		return
	}

	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-sub.ch:
			if ev.tipo == "reaccion" {
				if _, err := fmt.Fprintf(w, "event: reaccion\ndata: %s\n\n", ev.datos); err != nil {
					return
				}
				flusher.Flush()
				continue
			}
			if !enviar() {
				return
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

var reaccionesPermitidas = map[string]bool{
	"🔥": true, "❤️": true, "👏": true, "🕺": true,
}

func (s *Server) jamReaccion(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	emoji := strings.TrimSpace(r.FormValue("emoji"))
	if !reaccionesPermitidas[emoji] {
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Reacción no válida."})
		return
	}
	nombre, _ := s.store.NombreUsuario(r.Context(), uid)
	s.jam.enviarReaccion(g.ID, nombre, emoji)
	escribirJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) jamAgregar(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	enlace := strings.TrimSpace(r.FormValue("enlace"))
	c, err := s.resolver.Resolver(r.Context(), enlace)
	if err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": s.mensajeError(err)})
		return
	}
	if _, err := s.store.JamAgregarCancion(r.Context(), g.ID, uid, c); err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": s.mensajeError(err)})
		return
	}
	// Si hay cuenta de YouTube conectada y la canción no tiene ID de YouTube,
	// intenta emparejarla de inmediato para que suene en el reproductor web.
	s.intentarEmparejarYouTubeJam(r.Context(), g.ID, uid)

	s.jam.notificar(g.ID)
	payload, err := s.construirJamPayload(r.Context(), g.ID, uid)
	if err != nil {
		s.fallo(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"mensaje": "Agregaste «" + c.Titulo + "» a la Jam.",
		"estado":  payload,
	})
}

func (s *Server) jamCargarPool(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	n, err := s.store.JamCargarDesdePool(r.Context(), g.ID, uid, 20)
	if err != nil {
		escribirJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": s.mensajeError(err)})
		return
	}
	if n > 0 {
		s.intentarEmparejarYouTubeJam(r.Context(), g.ID, uid)
		s.jam.notificar(g.ID)
	}
	payload, err := s.construirJamPayload(r.Context(), g.ID, uid)
	if err != nil {
		s.fallo(w, err)
		return
	}
	msg := "No había canciones nuevas en el pool para agregar."
	if n == 1 {
		msg = "Se agregó 1 canción del pool a la Jam."
	} else if n > 1 {
		msg = fmt.Sprintf("Se agregaron %d canciones del pool a la Jam.", n)
	}
	escribirJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"agregadas": n,
		"mensaje":   msg,
		"estado":    payload,
	})
}

func (s *Server) jamControl(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	accion := r.FormValue("accion")
	posMS, _ := strconv.Atoi(r.FormValue("posicion_ms"))
	itemID, _ := strconv.ParseInt(r.FormValue("item_id"), 10, 64)
	esperadoID, _ := strconv.ParseInt(r.FormValue("esperado_id"), 10, 64)

	if err := s.store.JamControl(r.Context(), g.ID, uid, accion, posMS, itemID, esperadoID); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": s.mensajeError(err)})
		return
	}
	s.jam.notificar(g.ID)
	payload, err := s.construirJamPayload(r.Context(), g.ID, uid)
	if err != nil {
		s.fallo(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"ok": true, "estado": payload})
}

func (s *Server) jamSpotifySync(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	if !s.con.Habilitada(conexion.Spotify) {
		escribirJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "Spotify no está configurado en el servidor."})
		return
	}
	sp, guardar, err := s.con.Spotify(r.Context(), uid)
	if err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": s.mensajePlataforma(r.Context(), uid, conexion.Spotify, err)})
		return
	}
	defer guardar()

	est, err := s.store.EstadoJam(r.Context(), g.ID, uid)
	if err != nil {
		s.fallo(w, err)
		return
	}
	if est.Actual == nil || !est.Sonando {
		if err := sp.Pausar(r.Context()); err != nil && !errors.Is(err, spotify.ErrSinDispositivo) {
			escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": mensajeErrorSpotifyJam(err)})
			return
		}
		escribirJSON(w, http.StatusOK, map[string]any{"ok": true, "estado": "pausada"})
		return
	}

	spID := est.Actual.SpotifyID
	if spID == "" {
		c := pool.CancionEspejo{
			CancionID: est.Actual.CancionID,
			Titulo:    est.Actual.Titulo,
			Artista:   est.Actual.Artista,
			ISRC:      est.Actual.ISRC,
			DuracionS: (est.Actual.DuracionMS + 500) / 1000,
		}
		id, errMatch := espejo.EmparejarSpotify(r.Context(), s.store, sp, c)
		if errMatch != nil {
			escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": mensajeErrorSpotifyJam(errMatch)})
			return
		}
		spID = id
		if spID != "" {
			s.jam.notificar(g.ID)
		}
	}
	if spID == "" {
		escribirJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "Esta canción no se encontró automáticamente en Spotify."})
		return
	}

	pos := est.PosicionEn(time.Now().UTC())
	if err := sp.Reproducir(r.Context(), spID, pos); err != nil {
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": mensajeErrorSpotifyJam(err)})
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"ok": true, "estado": "sonando", "track_id": spID, "posicion_ms": pos})
}

func (s *Server) intentarEmparejarYouTubeJam(ctx context.Context, grupoID, usuarioID int64) {
	if !s.con.Habilitada(conexion.YouTube) {
		return
	}
	est, err := s.store.EstadoJam(ctx, grupoID, usuarioID)
	if err != nil || est.Actual == nil || est.Actual.YouTubeID != "" {
		return
	}
	_, _ = s.buscarYGuardarEmbedYouTube(ctx, *est.Actual, "")
}

func (s *Server) buscarYGuardarEmbedYouTube(ctx context.Context, c pool.JamItem, excluirID string) (string, error) {
	if !s.con.Habilitada(conexion.YouTube) {
		return "", errors.New("YouTube no está configurado en el servidor")
	}
	ytUID, ok, err := s.store.AlgunaCuenta(ctx, conexion.YouTube)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("conecta una cuenta de YouTube para buscar versiones embebibles automáticamente")
	}
	yt, guardar, err := s.con.YouTube(ctx, ytUID)
	if err != nil {
		return "", err
	}
	defer guardar()

	consulta := strings.TrimSpace(c.Artista + " " + c.Titulo + " audio")
	videos, err := yt.BuscarEmbebible(ctx, consulta, 6)
	if err != nil {
		return "", err
	}
	var ids []string
	var candidatos []string
	for _, v := range videos {
		if v.ID == "" || v.ID == excluirID {
			continue
		}
		ids = append(ids, v.ID)
		candidatos = append(candidatos, v.ID)
	}
	if len(candidatos) == 0 {
		return "", nil
	}
	elegido := candidatos[0]
	if c.DuracionMS > 0 {
		objetivoS := (c.DuracionMS + 500) / 1000
		if durs, err := yt.Duraciones(ctx, ids); err == nil {
			mejorDiff := 1 << 30
			for _, id := range candidatos {
				if d, ok := durs[id]; ok {
					diff := d - objetivoS
					if diff < 0 {
						diff = -diff
					}
					if diff <= 30 && diff < mejorDiff {
						mejorDiff = diff
						elegido = id
					}
				}
			}
		}
	}
	enlaces := []pool.Enlace{{
		Plataforma: "youtubeEmbed",
		TrackID:    elegido,
		URL:        "https://www.youtube.com/watch?v=" + elegido,
		Confianza:  pool.Busqueda,
	}}
	if err := s.store.JamActualizarMapeos(ctx, c.CancionID, enlaces); err != nil {
		return "", err
	}
	return elegido, nil
}

// jamEmbedAlternativo permite buscar automáticamente un video embebible de
// YouTube o asignar uno manualmente cuando la pista original bloquea iframe.
func (s *Server) jamEmbedAlternativo(w http.ResponseWriter, r *http.Request) {
	g, uid, ok := s.requerirMiembro(w, r)
	if !ok {
		return
	}
	cancionID, err := strconv.ParseInt(r.FormValue("cancion_id"), 10, 64)
	if err != nil || cancionID <= 0 {
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Canción inválida."})
		return
	}
	c, err := s.store.JamCancionDeGrupo(r.Context(), g.ID, cancionID)
	if errors.Is(err, pool.ErrNoEncontrado) {
		escribirJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "Esa canción no está en la Jam."})
		return
	}
	if err != nil {
		s.fallo(w, err)
		return
	}

	var nuevoID string
	switch r.FormValue("accion") {
	case "link":
		p, tid, errID := resolver.Identificar(r.FormValue("enlace"))
		if errID != nil || p != conexion.YouTube || tid == "" {
			escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Pega un link válido de YouTube o YouTube Music."})
			return
		}
		err = s.store.JamActualizarMapeos(r.Context(), c.CancionID, []pool.Enlace{{
			Plataforma: "youtubeEmbed",
			TrackID:    tid,
			URL:        "https://www.youtube.com/watch?v=" + tid,
			Confianza:  pool.Manual,
		}})
		if err != nil {
			s.fallo(w, err)
			return
		}
		nuevoID = tid

	case "buscar":
		excluir := strings.TrimSpace(r.FormValue("excluir_id"))
		id, errB := s.buscarYGuardarEmbedYouTube(r.Context(), c, excluir)
		if errB != nil {
			escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": errB.Error()})
			return
		}
		if id == "" {
			escribirJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "No encontré otra versión embebible en YouTube. Puedes pegar un link alternativo o abrirla en tu app."})
			return
		}
		nuevoID = id

	default:
		escribirJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Acción desconocida."})
		return
	}

	s.jam.notificar(g.ID)
	payload, err := s.construirJamPayload(r.Context(), g.ID, uid)
	if err != nil {
		s.fallo(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"youtube_id": nuevoID,
		"mensaje":    "Video alternativo actualizado para toda la sala.",
		"estado":     payload,
	})
}

func mensajeErrorSpotifyJam(err error) string {
	switch {
	case errors.Is(err, spotify.ErrSinDispositivo):
		return "Abre Spotify en tu celular o PC (y dale play un segundo) para activar tu dispositivo."
	case errors.Is(err, spotify.ErrRequierePremium):
		return "Sincronizar la reproducción automática en Spotify requiere cuenta Premium. Usa el reproductor web o el link directo."
	case errors.Is(err, spotify.ErrReconectar):
		return "Vuelve a conectar tu cuenta de Spotify para dar permiso de reproducción."
	case errors.Is(err, spotify.ErrLimite):
		return "Spotify pidió esperar unos segundos. Intenta de nuevo."
	default:
		return "No se pudo sincronizar con Spotify: " + err.Error()
	}
}

func escribirJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
