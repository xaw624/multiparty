package resolver

import "testing"

func TestIdentificarPlaylist(t *testing.T) {
	casos := []struct {
		url  string
		plat string
		id   string
		ok   bool
	}{
		{"https://music.youtube.com/playlist?list=PLabc123", "youtube", "PLabc123", true},
		{"https://www.youtube.com/watch?v=xyz&list=PLabc123", "youtube", "PLabc123", true},
		{"https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M?si=123", "spotify", "37i9dQZF1DXcBWIGoYBM5M", true},
		{"https://open.spotify.com/intl-es/playlist/37i9dQZF1DXcBWIGoYBM5M", "spotify", "37i9dQZF1DXcBWIGoYBM5M", true},
		{"https://www.deezer.com/mx/playlist/908622995", "deezer", "908622995", true},
		{"https://open.spotify.com/track/1ZMiCix7XSAbfAJlEZWMCp", "", "", false},
		{"https://www.youtube.com/watch?v=2fCaNZuPEhg", "", "", false},
		{"no-es-url", "", "", false},
	}
	for _, c := range casos {
		plat, id, ok := IdentificarPlaylist(c.url)
		if ok != c.ok || plat != c.plat || id != c.id {
			t.Errorf("IdentificarPlaylist(%q) = (%q, %q, %v), quiere (%q, %q, %v)",
				c.url, plat, id, ok, c.plat, c.id, c.ok)
		}
	}
}
