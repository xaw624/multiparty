package pool

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Usuario representa una persona registrada en Multiparty.
type Usuario struct {
	ID           int64
	Nombre       string
	Email        string
	PasswordHash string
}

// NormalizarEmail limpia espacios y convierte el correo a minúsculas.
func NormalizarEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// RegistrarUsuario crea un usuario con correo único y contraseña hasheada.
func (s *Store) RegistrarUsuario(ctx context.Context, nombre, email, passwordHash string) (Usuario, error) {
	email = NormalizarEmail(email)
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO usuarios (nombre, email, password_hash) VALUES (?, ?, ?)`,
		nombre, email, passwordHash)
	if err != nil {
		if strings.Contains(err.Error(), "usuarios.email") || strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return Usuario{}, ErrEmailEnUso
		}
		return Usuario{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Usuario{}, err
	}
	return Usuario{ID: id, Nombre: nombre, Email: email, PasswordHash: passwordHash}, nil
}

// UsuarioPorEmail busca un usuario por su correo (insensible a mayúsculas).
func (s *Store) UsuarioPorEmail(ctx context.Context, email string) (Usuario, error) {
	email = NormalizarEmail(email)
	var u Usuario
	var em, hash sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, nombre, email, password_hash FROM usuarios WHERE email = ?`, email).
		Scan(&u.ID, &u.Nombre, &em, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return Usuario{}, ErrNoEncontrado
	}
	if err != nil {
		return Usuario{}, err
	}
	u.Email = em.String
	u.PasswordHash = hash.String
	return u, nil
}

// UsuarioPorID devuelve los datos del usuario o ErrNoEncontrado.
func (s *Store) UsuarioPorID(ctx context.Context, id int64) (Usuario, error) {
	var u Usuario
	var em, hash sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, nombre, email, password_hash FROM usuarios WHERE id = ?`, id).
		Scan(&u.ID, &u.Nombre, &em, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return Usuario{}, ErrNoEncontrado
	}
	if err != nil {
		return Usuario{}, err
	}
	u.Email = em.String
	u.PasswordHash = hash.String
	return u, nil
}

// CuentasDeUsuario lista las cuentas de música conectadas por el usuario.
func (s *Store) CuentasDeUsuario(ctx context.Context, usuarioID int64) ([]Cuenta, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT plataforma, id_externo, COALESCE(nombre_externo, ''),
		       access_token_cifrado, refresh_token_cifrado
		FROM cuentas
		WHERE usuario_id = ?
		ORDER BY plataforma`, usuarioID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Cuenta
	for rows.Next() {
		c := Cuenta{UsuarioID: usuarioID}
		if err := rows.Scan(&c.Plataforma, &c.IDExterno, &c.NombreExterno,
			&c.AccessCifrado, &c.RefreshCifrado); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ActualizarNombreUsuario cambia el nombre visible de un usuario.
func (s *Store) ActualizarNombreUsuario(ctx context.Context, usuarioID int64, nombre string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE usuarios SET nombre = ? WHERE id = ?`, nombre, usuarioID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoEncontrado
	}
	return nil
}

// ActualizarPasswordHash guarda un nuevo hash de contraseña para el usuario.
func (s *Store) ActualizarPasswordHash(ctx context.Context, usuarioID int64, passwordHash string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE usuarios SET password_hash = ? WHERE id = ?`, passwordHash, usuarioID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNoEncontrado
	}
	return nil
}
