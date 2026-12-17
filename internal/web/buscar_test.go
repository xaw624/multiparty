package web

import (
	"net/http"
	"net/url"
	"testing"
)

func TestBuscadorYouTubeYImportarPlaylistPorLink(t *testing.T) {
	e := nuevoEntornoYouTube(t)
	ana := cliente(t)
	registrar(t, ana, e.app.URL, "Ana", "ana@ejemplo.com", "clave1234")
	resp, _ := post(t, ana, e.app.URL+"/grupos", url.Values{"nombre_grupo": {"Mix"}}, false)
	rutaG := resp.Request.URL.Path
	urlGrupo := e.app.URL + rutaG

	// Conectar YouTube para poder buscar e importar playlists.
	sinSeguir := *ana
	sinSeguir.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, _ = get(t, &sinSeguir, e.app.URL+"/cuentas/youtube/conectar?volver="+rutaG)
	destino, _ := url.Parse(resp.Header.Get("Location"))
	get(t, ana, e.app.URL+"/cuentas/youtube/callback?code=abc&state="+destino.Query().Get("state"))

	// Buscar por nombre en YouTube devuelve JSON paginado con link listo para agregar.
	resp, cuerpo := get(t, ana, urlGrupo+"/buscar?q=Cancion+Uno&fuente=youtube&pagina=1")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /buscar youtube: %d %s", resp.StatusCode, cuerpo)
	}
	debeContener(t, cuerpo, `"ok":true`, `"fuente":"youtube"`, `"pagina":1`, "Canción Uno", "https://music.youtube.com/watch?v=v1")

	// Importar lista completa de YouTube por link con mezcla aleatoria.
	resp, cuerpo = post(t, ana, urlGrupo+"/importar-link", url.Values{
		"enlace":  {"https://music.youtube.com/playlist?list=PLmio"},
		"mezclar": {"1"},
	}, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /importar-link: %d %s", resp.StatusCode, cuerpo)
	}
	debeContener(t, cuerpo, "Playlist importada:", "Importada Uno", "Canción Uno")
}
