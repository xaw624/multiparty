package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotEnv(t *testing.T) {
	ruta := filepath.Join(t.TempDir(), ".env")
	contenido := "# comentario\nTEST_MP_A=hola\nTEST_MP_B=\"con espacios\"\nTEST_MP_EXISTE=del_archivo\n"
	if err := os.WriteFile(ruta, []byte(contenido), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_MP_EXISTE", "del_entorno")
	t.Cleanup(func() {
		os.Unsetenv("TEST_MP_A")
		os.Unsetenv("TEST_MP_B")
	})

	LoadDotEnv(ruta)

	if got := os.Getenv("TEST_MP_A"); got != "hola" {
		t.Errorf("TEST_MP_A = %q, quiere hola", got)
	}
	if got := os.Getenv("TEST_MP_B"); got != "con espacios" {
		t.Errorf("TEST_MP_B = %q, quiere 'con espacios'", got)
	}
	if got := os.Getenv("TEST_MP_EXISTE"); got != "del_entorno" {
		t.Errorf("TEST_MP_EXISTE = %q, no debió sobrescribir el entorno", got)
	}
}
