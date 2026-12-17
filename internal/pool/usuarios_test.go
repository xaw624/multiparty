package pool

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/xaw624/multiparty/internal/db"
)

func TestRegistrarYBuscarUsuario(t *testing.T) {
	ctx := context.Background()
	database, err := db.Open(filepath.Join(t.TempDir(), "usuarios.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(ctx, database); err != nil {
		t.Fatal(err)
	}
	st := NewStore(database)

	u, err := st.RegistrarUsuario(ctx, "Ana", "  Ana@Ejemplo.COM ", "hash-1")
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "ana@ejemplo.com" {
		t.Errorf("email normalizado = %q", u.Email)
	}

	// Correo duplicado con otras mayúsculas.
	if _, err := st.RegistrarUsuario(ctx, "Otra", "ANA@ejemplo.com", "hash-2"); !errors.Is(err, ErrEmailEnUso) {
		t.Errorf("duplicado: err = %v, quiere ErrEmailEnUso", err)
	}

	leido, err := st.UsuarioPorEmail(ctx, "ANA@EJEMPLO.COM")
	if err != nil {
		t.Fatal(err)
	}
	if leido.ID != u.ID || leido.Nombre != "Ana" || leido.PasswordHash != "hash-1" {
		t.Errorf("UsuarioPorEmail = %+v", leido)
	}

	porID, err := st.UsuarioPorID(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if porID.Email != "ana@ejemplo.com" || porID.Nombre != "Ana" {
		t.Errorf("UsuarioPorID = %+v", porID)
	}

	if _, err := st.UsuarioPorEmail(ctx, "nadie@ejemplo.com"); !errors.Is(err, ErrNoEncontrado) {
		t.Errorf("inexistente: err = %v", err)
	}
}
