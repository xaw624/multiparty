package web

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/xaw624/multiparty/internal/db"
)

func TestPerfilYRateLimiting(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "perfil.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(context.Background(), database); err != nil {
		t.Fatal(err)
	}
	srv, err := New(database, slog.New(slog.NewTextHandler(io.Discard, nil)), Opciones{
		Resolver:        resolvedorFalso{},
		Secreto:         []byte("clave-de-prueba"),
		MaxIntentosAuth: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Routes())
	t.Cleanup(ts.Close)

	ana := cliente(t)
	registrar(t, ana, ts.URL, "Ana", "ana@ejemplo.com", "clave1234")

	// Perfil accesible y permite cambiar nombre y contraseña.
	_, cuerpo := get(t, ana, ts.URL+"/perfil")
	debeContener(t, cuerpo, "Mi perfil", "ana@ejemplo.com", "Ana")

	_, cuerpo = post(t, ana, ts.URL+"/perfil/nombre", url.Values{"nombre": {"Ana María"}}, false)
	debeContener(t, cuerpo, "Nombre actualizado", "Ana María")

	_, cuerpo = post(t, ana, ts.URL+"/perfil/contrasena", url.Values{
		"actual": {"clave1234"},
		"nueva":  {"nuevaClave99"},
	}, false)
	debeContener(t, cuerpo, "Contraseña actualizada")

	// Probar login con nueva contraseña (usando otra IP simulada para no mezclar con rate limit).
	otro := cliente(t)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/login", strings.NewReader(url.Values{
		"email": {"ana@ejemplo.com"}, "password": {"nuevaClave99"},
	}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("CF-Connecting-IP", "203.0.113.10")
	resp, err := otro.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Request.URL.Path != "/" {
		t.Fatalf("login con nueva contraseña terminó en %s", resp.Request.URL.Path)
	}

	// Rate limit: 3 intentos permitidos, el 4to devuelve 429.
	for i := 1; i <= 4; i++ {
		r, _ := http.NewRequest(http.MethodPost, ts.URL+"/login", strings.NewReader(url.Values{
			"email": {"ana@ejemplo.com"}, "password": {"mal"},
		}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("CF-Connecting-IP", "198.51.100.7")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if i <= 3 && res.StatusCode == http.StatusTooManyRequests {
			t.Fatalf("intento %d bloqueado antes de tiempo", i)
		}
		if i == 4 && res.StatusCode != http.StatusTooManyRequests {
			t.Fatalf("intento 4: status = %d, quiere 429", res.StatusCode)
		}
	}
}

func TestGestionGrupoReiniciarYExportar(t *testing.T) {
	e := nuevoEntornoYouTube(t)
	beto := cliente(t)
	registrar(t, beto, e.app.URL, "Beto", "beto@ejemplo.com", "clave1234")

	resp, _ := post(t, beto, e.app.URL+"/grupos", url.Values{"nombre_grupo": {"Original"}}, false)
	rutaG := resp.Request.URL.Path
	urlGrupo := e.app.URL + rutaG

	// Agrega canción, la marca escuchada y reinicia ventana -> vuelve a aparecer.
	post(t, beto, urlGrupo+"/aportes", url.Values{"enlace": {"https://open.spotify.com/track/1"}}, true)
	_, cuerpo := post(t, beto, urlGrupo+"/escuchada/0", nil, true)
	debeContener(t, cuerpo, "Volver a empezar el pool")

	_, cuerpo = post(t, beto, urlGrupo+"/reiniciar-ventana", nil, true)
	debeContener(t, cuerpo, "Volviste al inicio del pool", "Canción Uno")

	// Renombrar grupo.
	_, cuerpo = post(t, beto, urlGrupo+"/renombrar", url.Values{"nombre": {"Renombrado"}}, true)
	debeContener(t, cuerpo, "Nombre del grupo actualizado", "Renombrado")

	// Conectar Spotify y exportar pool completo.
	sinSeguir := *beto
	sinSeguir.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, _ = get(t, &sinSeguir, e.app.URL+"/cuentas/spotify/conectar?volver="+rutaG)
	destino, _ := url.Parse(resp.Header.Get("Location"))
	get(t, beto, e.app.URL+"/cuentas/spotify/callback?code=abc&state="+destino.Query().Get("state"))

	_, cuerpo = post(t, beto, urlGrupo+"/exportar/spotify", nil, true)
	debeContener(t, cuerpo, "Playlist completa creada en Spotify (1 canciones)")

	// Regenerar link de invitación invalida el anterior.
	resp, _ = post(t, beto, urlGrupo+"/regenerar-codigo", nil, false)
	nuevaRuta := resp.Request.URL.Path
	if nuevaRuta == rutaG || !strings.HasPrefix(nuevaRuta, "/g/") {
		t.Fatalf("regenerar-codigo: %s (antes %s)", nuevaRuta, rutaG)
	}
	respOld, _ := get(t, beto, urlGrupo)
	if respOld.StatusCode != http.StatusNotFound {
		t.Errorf("código anterior: %d, quiere 404", respOld.StatusCode)
	}

	// Salir del grupo siendo el último miembro elimina el grupo vacío.
	resp, _ = post(t, beto, e.app.URL+nuevaRuta+"/salir", nil, false)
	if resp.Request.URL.Path != "/" {
		t.Fatalf("salir redirigió a %s, quiere /", resp.Request.URL.Path)
	}
	respBorrado, _ := get(t, beto, e.app.URL+nuevaRuta)
	if respBorrado.StatusCode != http.StatusNotFound {
		t.Errorf("grupo vacío tras salir: %d, quiere 404", respBorrado.StatusCode)
	}
}

func TestJamPresenciaReaccionesYAutoPool(t *testing.T) {
	ts := servidorPrueba(t)
	ana, beto := cliente(t), cliente(t)
	registrar(t, ana, ts.URL, "Ana", "ana@ejemplo.com", "clave1234")
	registrar(t, beto, ts.URL, "Beto", "beto@ejemplo.com", "clave1234")

	resp, _ := post(t, ana, ts.URL+"/grupos", url.Values{"nombre_grupo": {"Fiesta"}}, false)
	urlGrupo := ts.URL + resp.Request.URL.Path
	post(t, beto, urlGrupo+"/unirse", nil, false)
	post(t, ana, urlGrupo+"/aportes", url.Values{"enlace": {"https://open.spotify.com/track/1"}}, true)
	post(t, beto, urlGrupo+"/aportes", url.Values{"enlace": {"https://open.spotify.com/track/2"}}, true)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reqSSE, _ := http.NewRequestWithContext(ctx, http.MethodGet, urlGrupo+"/jam/eventos", nil)
	respSSE, err := beto.Do(reqSSE)
	if err != nil {
		t.Fatal(err)
	}
	defer respSSE.Body.Close()

	estados := make(chan jamPayload, 16)
	reacciones := make(chan map[string]string, 8)
	go func() {
		sc := bufio.NewScanner(respSSE.Body)
		var evento string
		for sc.Scan() {
			l := sc.Text()
			if strings.HasPrefix(l, "event: ") {
				evento = strings.TrimPrefix(l, "event: ")
			} else if strings.HasPrefix(l, "data: ") {
				raw := strings.TrimPrefix(l, "data: ")
				switch evento {
				case "estado":
					var p jamPayload
					if json.Unmarshal([]byte(raw), &p) == nil {
						estados <- p
					}
				case "reaccion":
					var m map[string]string
					if json.Unmarshal([]byte(raw), &m) == nil {
						reacciones <- m
					}
				}
			}
		}
	}()

	// Presencia incluye "Beto".
	select {
	case ev := <-estados:
		encontrado := false
		for _, n := range ev.OyentesLista {
			if n == "Beto" {
				encontrado = true
			}
		}
		if !encontrado {
			t.Fatalf("oyentes_lista = %v, quiere incluir Beto", ev.OyentesLista)
		}
	case <-ctx.Done():
		t.Fatal("timeout esperando estado inicial SSE")
	}

	// Reacción en vivo llega al stream de Beto.
	resp, _ = post(t, ana, urlGrupo+"/jam/reaccion", url.Values{"emoji": {"🔥"}}, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reaccion: %d", resp.StatusCode)
	}
	select {
	case r := <-reacciones:
		if r["emoji"] != "🔥" || r["usuario"] != "Ana" {
			t.Errorf("reaccion recibida = %+v", r)
		}
	case <-ctx.Done():
		t.Fatal("timeout esperando reacción SSE")
	}

	// Auto-pool: activarlo y avanzar en cola vacía jala canción del pool automáticamente.
	post(t, ana, urlGrupo+"/jam/control", url.Values{"accion": {"auto_pool"}}, false)
	resp, cuerpo := post(t, ana, urlGrupo+"/jam/control", url.Values{"accion": {"siguiente"}}, false)
	if resp.StatusCode != http.StatusOK || !strings.Contains(cuerpo, `"auto_pool":true`) || !strings.Contains(cuerpo, "Canción Uno") {
		t.Fatalf("auto_pool siguiente: %d %s", resp.StatusCode, cuerpo)
	}
}

func TestServiceWorkerYOffline(t *testing.T) {
	ts := servidorPrueba(t)
	resp, cuerpo := get(t, cliente(t), ts.URL+"/sw.js")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Service-Worker-Allowed") != "/" {
		t.Fatalf("GET /sw.js: %d, header=%q", resp.StatusCode, resp.Header.Get("Service-Worker-Allowed"))
	}
	debeContener(t, cuerpo, "multiparty-v3", "/static/offline.html")

	resp, cuerpo = get(t, cliente(t), ts.URL+"/static/offline.html")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /static/offline.html: %d", resp.StatusCode)
	}
	debeContener(t, cuerpo, "Sin conexión")
}
