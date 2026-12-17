package cifrado

import "testing"

func TestHashYVerificarContrasena(t *testing.T) {
	h1, err := HashContrasena("mi-clave-segura")
	if err != nil {
		t.Fatal(err)
	}
	h2, err := HashContrasena("mi-clave-segura")
	if err != nil {
		t.Fatal(err)
	}
	if h1 == h2 {
		t.Fatal("dos hashes de la misma contraseña deben usar sales distintas")
	}
	if !VerificarContrasena(h1, "mi-clave-segura") {
		t.Error("debería aceptar la contraseña correcta")
	}
	if VerificarContrasena(h1, "otra-clave") {
		t.Error("no debería aceptar una contraseña distinta")
	}
	if VerificarContrasena("formato-roto", "mi-clave-segura") {
		t.Error("no debería aceptar un hash mal formado")
	}
	if _, err := HashContrasena(""); err == nil {
		t.Error("no debería permitir contraseña vacía")
	}
}
