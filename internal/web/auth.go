package web

import (
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/xaw624/multiparty/internal/cifrado"
	"github.com/xaw624/multiparty/internal/pool"
)

const (
	minContrasena = 8
	maxContrasena = 128
	maxEmail      = 120
)

// sesionVista contiene la información mínima de sesión para el encabezado.
type sesionVista struct {
	Autenticado bool
	Nombre      string
	Email       string
}

type datosAuth struct {
	Sesion sesionVista
	Nombre string
	Email  string
	Volver string
	Error  string
}

func (s *Server) sesionActual(r *http.Request) sesionVista {
	uid, ok := s.ses.leer(r)
	if !ok {
		return sesionVista{}
	}
	u, err := s.store.UsuarioPorID(r.Context(), uid)
	if err != nil {
		return sesionVista{}
	}
	return sesionVista{
		Autenticado: true,
		Nombre:      u.Nombre,
		Email:       u.Email,
	}
}

// rutaSegura permite volver solo al inicio, al perfil o a una ruta de grupo,
// evitando redirecciones abiertas a otros dominios o rutas arbitrarias.
func rutaSegura(volver string) string {
	if volver == "/" || volver == "/perfil" || rutaGrupo.MatchString(volver) {
		return volver
	}
	return "/"
}

func urlConVolver(base, volver string) string {
	v := rutaSegura(volver)
	if v == "/" {
		return base
	}
	return base + "?volver=" + url.QueryEscape(v)
}

func validarEmail(raw string) (string, bool) {
	e := pool.NormalizarEmail(raw)
	if e == "" || utf8.RuneCountInString(e) > maxEmail {
		return "", false
	}
	addr, err := mail.ParseAddress(e)
	if err != nil || addr.Address != e {
		return "", false
	}
	_, dominio, ok := strings.Cut(e, "@")
	if !ok || !strings.Contains(dominio, ".") || strings.HasPrefix(dominio, ".") || strings.HasSuffix(dominio, ".") {
		return "", false
	}
	return e, true
}

func (s *Server) loginVer(w http.ResponseWriter, r *http.Request) {
	volver := rutaSegura(r.URL.Query().Get("volver"))
	if _, _, ok := s.usuarioActual(r); ok {
		http.Redirect(w, r, volver, http.StatusSeeOther)
		return
	}
	s.render(w, "login.html", datosAuth{Volver: volver})
}

func (s *Server) loginEnviar(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	volver := rutaSegura(r.FormValue("volver"))
	email := pool.NormalizarEmail(r.FormValue("email"))
	pass := r.FormValue("password")

	if !s.limAuth.permitir(r) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		s.render(w, "login.html", datosAuth{Email: email, Volver: volver, Error: "Demasiados intentos seguidos. Espera unos minutos y vuelve a intentar."})
		return
	}

	if email == "" || pass == "" {
		s.render(w, "login.html", datosAuth{Email: email, Volver: volver, Error: "Escribe tu correo y contraseña."})
		return
	}
	u, err := s.store.UsuarioPorEmail(r.Context(), email)
	if errors.Is(err, pool.ErrNoEncontrado) || (err == nil && !cifrado.VerificarContrasena(u.PasswordHash, pass)) {
		s.render(w, "login.html", datosAuth{Email: email, Volver: volver, Error: "Correo o contraseña incorrectos."})
		return
	}
	if err != nil {
		s.fallo(w, err)
		return
	}
	s.ses.establecer(w, r, u.ID)
	http.Redirect(w, r, volver, http.StatusSeeOther)
}

func (s *Server) registroVer(w http.ResponseWriter, r *http.Request) {
	volver := rutaSegura(r.URL.Query().Get("volver"))
	if _, _, ok := s.usuarioActual(r); ok {
		http.Redirect(w, r, volver, http.StatusSeeOther)
		return
	}
	s.render(w, "registro.html", datosAuth{Volver: volver})
}

func (s *Server) registroEnviar(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	volver := rutaSegura(r.FormValue("volver"))
	nombre, okNombre := limpiar(r.FormValue("nombre"), 40)
	emailRaw := strings.TrimSpace(r.FormValue("email"))
	email, okEmail := validarEmail(emailRaw)
	pass := r.FormValue("password")

	fallar := func(msg string) {
		s.render(w, "registro.html", datosAuth{
			Nombre: strings.TrimSpace(r.FormValue("nombre")),
			Email:  emailRaw,
			Volver: volver,
			Error:  msg,
		})
	}
	if !s.limAuth.permitir(r) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		fallar("Demasiados intentos seguidos. Espera unos minutos y vuelve a intentar.")
		return
	}
	if !okNombre {
		fallar("Tu nombre debe tener entre 1 y 40 caracteres.")
		return
	}
	if !okEmail {
		fallar("Escribe un correo electrónico válido.")
		return
	}
	largo := utf8.RuneCountInString(pass)
	if largo < minContrasena || largo > maxContrasena {
		fallar("La contraseña debe tener entre 8 y 128 caracteres.")
		return
	}
	hash, err := cifrado.HashContrasena(pass)
	if err != nil {
		s.fallo(w, err)
		return
	}
	u, err := s.store.RegistrarUsuario(r.Context(), nombre, email, hash)
	if errors.Is(err, pool.ErrEmailEnUso) {
		fallar("Ese correo ya tiene una cuenta. Inicia sesión en su lugar.")
		return
	}
	if err != nil {
		s.fallo(w, err)
		return
	}
	s.ses.establecer(w, r, u.ID)
	http.Redirect(w, r, volver, http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	s.ses.borrar(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
