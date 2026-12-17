package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestRegistroLoginLogoutYMultiDispositivo(t *testing.T) {
	ts := servidorPrueba(t)
	pc := cliente(t)
	movil := cliente(t)

	// Inicio sin sesión muestra botones de cuenta y no el formulario de crear grupo.
	_, cuerpo := get(t, pc, ts.URL+"/")
	debeContener(t, cuerpo, "Crear cuenta", "Iniciar sesión")
	if strings.Contains(cuerpo, `action="/grupos"`) {
		t.Error("sin sesión no debe mostrarse el formulario para crear grupo")
	}

	// Crear grupo sin sesión redirige a /login.
	resp, _ := post(t, pc, ts.URL+"/grupos", url.Values{"nombre_grupo": {"SinLogin"}}, false)
	if resp.Request.URL.Path != "/login" {
		t.Fatalf("crear grupo sin sesión redirigió a %s, quiere /login", resp.Request.URL.Path)
	}

	// Validaciones de registro.
	_, cuerpo = post(t, pc, ts.URL+"/registro", url.Values{
		"nombre": {"Ana"}, "email": {"invalido"}, "password": {"clave1234"},
	}, false)
	debeContener(t, cuerpo, "correo electrónico válido")

	_, cuerpo = post(t, pc, ts.URL+"/registro", url.Values{
		"nombre": {"Ana"}, "email": {"ana@ejemplo.com"}, "password": {"corta"},
	}, false)
	debeContener(t, cuerpo, "entre 8 y 128")

	// Registro válido.
	registrar(t, pc, ts.URL, "Ana", "Ana@Ejemplo.com", "secreto123")
	_, cuerpo = post(t, pc, ts.URL+"/grupos", url.Values{"nombre_grupo": {"Viernes"}}, false)
	debeContener(t, cuerpo, "Viernes", "Hola, Ana")

	// Registro duplicado falla.
	otro := cliente(t)
	_, cuerpo = post(t, otro, ts.URL+"/registro", url.Values{
		"nombre": {"Otra"}, "email": {"ana@ejemplo.com"}, "password": {"secreto123"},
	}, false)
	debeContener(t, cuerpo, "ya tiene una cuenta")

	// Login con contraseña incorrecta falla.
	_, cuerpo = post(t, movil, ts.URL+"/login", url.Values{
		"email": {"ana@ejemplo.com"}, "password": {"incorrecta"},
	}, false)
	debeContener(t, cuerpo, "Correo o contraseña incorrectos")

	// Login desde otro dispositivo recupera los grupos de Ana.
	resp, cuerpo = post(t, movil, ts.URL+"/login", url.Values{
		"email": {"ANA@ejemplo.com"}, "password": {"secreto123"},
	}, false)
	if resp.Request.URL.Path != "/" {
		t.Fatalf("login terminó en %s, quiere /", resp.Request.URL.Path)
	}
	debeContener(t, cuerpo, "Hola, Ana", "Viernes")

	// Logout cierra la sesión.
	resp, _ = post(t, pc, ts.URL+"/logout", nil, false)
	if resp.Request.URL.Path != "/login" {
		t.Fatalf("logout terminó en %s, quiere /login", resp.Request.URL.Path)
	}
	_, cuerpo = get(t, pc, ts.URL+"/")
	if strings.Contains(cuerpo, "Hola, Ana") {
		t.Error("tras logout no debería seguir la sesión activa")
	}
}

func TestInvitacionConLoginYProteccionVolver(t *testing.T) {
	ts := servidorPrueba(t)
	ana, beto := cliente(t), cliente(t)
	registrar(t, ana, ts.URL, "Ana", "ana@ejemplo.com", "clave1234")
	resp, _ := post(t, ana, ts.URL+"/grupos", url.Values{"nombre_grupo": {"Jam"}}, false)
	rutaG := resp.Request.URL.Path

	// Beto se registra con volver al grupo invitado y aterriza de vuelta en la invitación.
	resp, cuerpo := post(t, beto, ts.URL+"/registro", url.Values{
		"nombre":   {"Beto"},
		"email":    {"beto@ejemplo.com"},
		"password": {"clave1234"},
		"volver":   {rutaG},
	}, false)
	if resp.Request.URL.Path != rutaG {
		t.Fatalf("tras registro volvió a %s, quiere %s", resp.Request.URL.Path, rutaG)
	}
	debeContener(t, cuerpo, "Te unirás como <strong>Beto</strong>", "Unirme")

	// Intento de redirección abierta en login se neutraliza a "/".
	carlos := cliente(t)
	registrar(t, carlos, ts.URL, "Carlos", "carlos@ejemplo.com", "clave1234")
	post(t, carlos, ts.URL+"/logout", nil, false)

	sinSeguir := *carlos
	sinSeguir.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, _ = post(t, &sinSeguir, ts.URL+"/login", url.Values{
		"email":    {"carlos@ejemplo.com"},
		"password": {"clave1234"},
		"volver":   {"https://malo.test/phish"},
	}, false)
	if loc := resp.Header.Get("Location"); loc != "/" {
		t.Errorf("Location = %q, quiere /", loc)
	}
}
