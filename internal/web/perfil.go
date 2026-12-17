package web

import (
	"net/http"
	"unicode/utf8"

	"github.com/xaw624/multiparty/internal/cifrado"
	"github.com/xaw624/multiparty/internal/conexion"
)

type datosPerfil struct {
	Sesion            sesionVista
	YouTubeDisponible bool
	SpotifyDisponible bool
	CuentaYouTube     cuentaResumen
	CuentaSpotify     cuentaResumen
	Error             string
	Mensaje           string
}

func (s *Server) perfilVer(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := s.usuarioActual(r)
	if !ok {
		http.Redirect(w, r, "/login?volver=/perfil", http.StatusSeeOther)
		return
	}
	a := avisoDeURL(r.URL.Query())
	s.renderPerfil(w, r, uid, a.Error, a.Mensaje)
}

func (s *Server) renderPerfil(w http.ResponseWriter, r *http.Request, uid int64, msgError, msgOk string) {
	d := datosPerfil{
		Sesion:            s.sesionActual(r),
		YouTubeDisponible: s.con.Habilitada(conexion.YouTube),
		SpotifyDisponible: s.con.Habilitada(conexion.Spotify),
		Error:             msgError,
		Mensaje:           msgOk,
	}
	cuentas, err := s.store.CuentasDeUsuario(r.Context(), uid)
	if err != nil {
		s.fallo(w, err)
		return
	}
	for _, c := range cuentas {
		activa := len(c.AccessCifrado) > 0 || len(c.RefreshCifrado) > 0
		if !activa {
			continue
		}
		switch c.Plataforma {
		case conexion.YouTube:
			d.CuentaYouTube = cuentaResumen{Conectada: true, Nombre: c.NombreExterno}
		case conexion.Spotify:
			d.CuentaSpotify = cuentaResumen{Conectada: true, Nombre: c.NombreExterno}
		}
	}
	s.render(w, "perfil.html", d)
}

func (s *Server) perfilNombre(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := s.usuarioActual(r)
	if !ok {
		http.Redirect(w, r, "/login?volver=/perfil", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	nombre, valido := limpiar(r.FormValue("nombre"), 40)
	if !valido {
		s.renderPerfil(w, r, uid, "Tu nombre debe tener entre 1 y 40 caracteres.", "")
		return
	}
	if err := s.store.ActualizarNombreUsuario(r.Context(), uid, nombre); err != nil {
		s.fallo(w, err)
		return
	}
	s.renderPerfil(w, r, uid, "", "Nombre actualizado.")
}

func (s *Server) perfilContrasena(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := s.usuarioActual(r)
	if !ok {
		http.Redirect(w, r, "/login?volver=/perfil", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	actual := r.FormValue("actual")
	nueva := r.FormValue("nueva")

	u, err := s.store.UsuarioPorID(r.Context(), uid)
	if err != nil {
		s.fallo(w, err)
		return
	}
	if u.PasswordHash != "" && !cifrado.VerificarContrasena(u.PasswordHash, actual) {
		s.renderPerfil(w, r, uid, "La contraseña actual no coincide.", "")
		return
	}
	largo := utf8.RuneCountInString(nueva)
	if largo < minContrasena || largo > maxContrasena {
		s.renderPerfil(w, r, uid, "La nueva contraseña debe tener entre 8 y 128 caracteres.", "")
		return
	}
	hash, err := cifrado.HashContrasena(nueva)
	if err != nil {
		s.fallo(w, err)
		return
	}
	if err := s.store.ActualizarPasswordHash(r.Context(), uid, hash); err != nil {
		s.fallo(w, err)
		return
	}
	s.renderPerfil(w, r, uid, "", "Contraseña actualizada.")
}
