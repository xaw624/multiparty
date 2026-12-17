package web

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// limitadorIP limita intentos repetidos (p. ej. /login y /registro) por IP en
// una ventana deslizante en memoria.
type limitadorIP struct {
	mu       sync.Mutex
	max      int
	ventana  time.Duration
	intentos map[string][]time.Time
}

func nuevoLimitador(max int, ventana time.Duration) *limitadorIP {
	return &limitadorIP{
		max:      max,
		ventana:  ventana,
		intentos: map[string][]time.Time{},
	}
}

func (l *limitadorIP) permitir(r *http.Request) bool {
	if l == nil || l.max <= 0 {
		return true
	}
	ip := ipCliente(r)
	ahora := time.Now()
	corte := ahora.Add(-l.ventana)

	l.mu.Lock()
	defer l.mu.Unlock()

	prev := l.intentos[ip]
	activos := prev[:0]
	for _, t := range prev {
		if t.After(corte) {
			activos = append(activos, t)
		}
	}
	if len(activos) >= l.max {
		l.intentos[ip] = activos
		return false
	}
	l.intentos[ip] = append(activos, ahora)

	// Limpieza ligera si el mapa crece mucho.
	if len(l.intentos) > 2000 {
		for k, ts := range l.intentos {
			if len(ts) == 0 || !ts[len(ts)-1].After(corte) {
				delete(l.intentos, k)
			}
		}
	}
	return true
}

func ipCliente(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
		return ip
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		primera, _, _ := strings.Cut(xff, ",")
		if ip := strings.TrimSpace(primera); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}
