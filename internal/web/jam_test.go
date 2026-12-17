package web

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestJamEnVivoSSEControlesYPool(t *testing.T) {
	ts := servidorPrueba(t)
	ana, beto := cliente(t), cliente(t)
	registrar(t, ana, ts.URL, "Ana", "ana@ejemplo.com", "clave1234")
	registrar(t, beto, ts.URL, "Beto", "beto@ejemplo.com", "clave1234")

	resp, _ := post(t, ana, ts.URL+"/grupos", url.Values{"nombre_grupo": {"JamTeam"}}, false)
	rutaG := resp.Request.URL.Path
	urlGrupo := ts.URL + rutaG

	// Beto se une y Ana aporta una canción al pool.
	post(t, beto, urlGrupo+"/unirse", nil, false)
	post(t, ana, urlGrupo+"/aportes", url.Values{"enlace": {"https://open.spotify.com/track/1"}}, true)

	// Página de la Jam renderiza correctamente.
	resp, cuerpo := get(t, ana, urlGrupo+"/jam")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /jam: %d", resp.StatusCode)
	}
	debeContener(t, cuerpo, "Jam · JamTeam", "Traer canciones del pool", "jam.js")

	// Beto se conecta al stream SSE en vivo.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reqSSE, _ := http.NewRequestWithContext(ctx, http.MethodGet, urlGrupo+"/jam/eventos", nil)
	respSSE, err := beto.Do(reqSSE)
	if err != nil {
		t.Fatal(err)
	}
	defer respSSE.Body.Close()

	eventos := make(chan jamPayload, 8)
	go func() {
		sc := bufio.NewScanner(respSSE.Body)
		for sc.Scan() {
			linea := sc.Text()
			if strings.HasPrefix(linea, "data: ") {
				var p jamPayload
				if json.Unmarshal([]byte(strings.TrimPrefix(linea, "data: ")), &p) == nil {
					eventos <- p
				}
			}
		}
	}()

	// Primer evento SSE (estado inicial vacío).
	select {
	case ev := <-eventos:
		if ev.Actual != nil || ev.Oyentes < 1 {
			t.Fatalf("primer evento inesperado: %+v", ev)
		}
	case <-ctx.Done():
		t.Fatal("timeout esperando primer evento SSE")
	}

	// Ana trae canciones del pool a la Jam -> Beto recibe el cambio en vivo.
	resp, cuerpo = post(t, ana, urlGrupo+"/jam/cargar-pool", nil, false)
	if resp.StatusCode != http.StatusOK || !strings.Contains(cuerpo, `"agregadas":1`) {
		t.Fatalf("cargar-pool: %d %s", resp.StatusCode, cuerpo)
	}

	var recibido jamPayload
	esperando := true
	for esperando {
		select {
		case ev := <-eventos:
			if ev.Actual != nil && ev.Actual.Titulo == "Canción Uno" && ev.Sonando {
				recibido = ev
				esperando = false
			}
		case <-ctx.Done():
			t.Fatal("timeout esperando evento SSE tras cargar-pool")
		}
	}

	// Ana agrega una segunda canción y pausa la Jam.
	resp, cuerpo = post(t, ana, urlGrupo+"/jam/agregar", url.Values{"enlace": {"https://open.spotify.com/track/2"}}, false)
	if resp.StatusCode != http.StatusOK || !strings.Contains(cuerpo, "Canción Dos") {
		t.Fatalf("jam/agregar: %d %s", resp.StatusCode, cuerpo)
	}
	resp, _ = post(t, ana, urlGrupo+"/jam/control", url.Values{"accion": {"pause"}}, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("jam/control pause: %d", resp.StatusCode)
	}

	// Beto recibe el evento de pausa con Canción Dos en cola.
	for {
		select {
		case ev := <-eventos:
			if !ev.Sonando && ev.Actual != nil && ev.Actual.ID == recibido.Actual.ID && len(ev.Cola) == 1 {
				goto probarEmbed
			}
		case <-ctx.Done():
			t.Fatal("timeout esperando evento SSE de pausa y cola")
		}
	}

probarEmbed:
	// Asignar manualmente un video alternativo de YouTube actualiza el youtube_id de la canción.
	resp, cuerpo = post(t, ana, urlGrupo+"/jam/embed-alternativo", url.Values{
		"accion":     {"link"},
		"cancion_id": {json.Number(strings.TrimSpace(fmtInt(recibido.Actual.CancionID))).String()},
		"enlace":     {"https://youtu.be/dQw4w9WgXcQ"},
	}, false)
	if resp.StatusCode != http.StatusOK || !strings.Contains(cuerpo, `"youtube_id":"dQw4w9WgXcQ"`) {
		t.Fatalf("embed-alternativo manual: %d %s", resp.StatusCode, cuerpo)
	}
}

func fmtInt(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}
