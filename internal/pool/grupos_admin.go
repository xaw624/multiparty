package pool

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// CancionPool representa una canción del orden común del grupo para exportar
// la playlist completa.
type CancionPool struct {
	CancionID int64
	Titulo    string
	Artista   string
	ISRC      string
	DuracionS int
	SpotifyID string
	YouTubeID string
}

// RenombrarGrupo cambia el nombre de un grupo si el usuario es miembro.
func (s *Store) RenombrarGrupo(ctx context.Context, grupoID, usuarioID int64, nombre string) error {
	return s.enTx(ctx, func(tx *sql.Tx) error {
		if _, _, err := miembroTx(ctx, tx, grupoID, usuarioID); err != nil {
			if errors.Is(err, ErrNoEncontrado) {
				return ErrNoPermitido
			}
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE grupos SET nombre = ? WHERE id = ?`, nombre, grupoID)
		return err
	})
}

// RegenerarCodigoGrupo cambia el código de invitación del grupo (el link
// anterior deja de funcionar) y devuelve el nuevo código.
func (s *Store) RegenerarCodigoGrupo(ctx context.Context, grupoID, usuarioID int64) (string, error) {
	nuevo := nuevoCodigo()
	err := s.enTx(ctx, func(tx *sql.Tx) error {
		if _, _, err := miembroTx(ctx, tx, grupoID, usuarioID); err != nil {
			if errors.Is(err, ErrNoEncontrado) {
				return ErrNoPermitido
			}
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE grupos SET codigo_invitacion = ? WHERE id = ?`, nuevo, grupoID)
		return err
	})
	return nuevo, err
}

// SalirDeGrupo quita al usuario del grupo y reordena el pool restante. Si era
// el último miembro, elimina el grupo vacío.
func (s *Store) SalirDeGrupo(ctx context.Context, grupoID, usuarioID int64) error {
	return s.enTx(ctx, func(tx *sql.Tx) error {
		miembroID, _, err := miembroTx(ctx, tx, grupoID, usuarioID)
		if err != nil {
			if errors.Is(err, ErrNoEncontrado) {
				return ErrNoPermitido
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM miembros WHERE id = ?`, miembroID); err != nil {
			return err
		}
		var restantes int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM miembros WHERE grupo_id = ?`, grupoID).Scan(&restantes); err != nil {
			return err
		}
		if restantes == 0 {
			_, err := tx.ExecContext(ctx, `DELETE FROM grupos WHERE id = ?`, grupoID)
			return err
		}
		return reordenar(ctx, tx, grupoID)
	})
}

// ReiniciarVentana devuelve el cursor del miembro al inicio del pool para
// volver a escuchar todas las canciones del grupo desde cero.
func (s *Store) ReiniciarVentana(ctx context.Context, grupoID, usuarioID int64) error {
	return s.enTx(ctx, func(tx *sql.Tx) error {
		miembroID, _, err := miembroTx(ctx, tx, grupoID, usuarioID)
		if err != nil {
			if errors.Is(err, ErrNoEncontrado) {
				return ErrNoPermitido
			}
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM ventana_items WHERE miembro_id = ?`, miembroID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE miembros SET cursor = 0 WHERE id = ?`, miembroID); err != nil {
			return err
		}
		return reordenar(ctx, tx, grupoID)
	})
}

// CancionesDelPool lista hasta limite canciones del orden común con sus IDs
// conocidos de Spotify y YouTube.
func (s *Store) CancionesDelPool(ctx context.Context, grupoID int64, limite int) ([]CancionPool, error) {
	if limite <= 0 {
		limite = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.titulo, c.artista, COALESCE(c.isrc, ''), COALESCE(c.duracion_ms, 0)
		FROM orden o
		JOIN aportes a ON a.id = o.aporte_id
		JOIN canciones c ON c.id = a.cancion_id
		WHERE o.grupo_id = ?
		ORDER BY o.posicion ASC
		LIMIT ?`, grupoID, limite)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []CancionPool
	var ids []int64
	vistos := map[int64]bool{}
	for rows.Next() {
		var c CancionPool
		var durMS int
		if err := rows.Scan(&c.CancionID, &c.Titulo, &c.Artista, &c.ISRC, &durMS); err != nil {
			return nil, err
		}
		c.DuracionS = (durMS + 500) / 1000
		out = append(out, c)
		if !vistos[c.CancionID] {
			vistos[c.CancionID] = true
			ids = append(ids, c.CancionID)
		}
	}
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return out, err
	}

	placeholders := strings.Repeat("?,", len(ids))
	placeholders = placeholders[:len(placeholders)-1]
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	mrows, err := s.db.QueryContext(ctx,
		`SELECT cancion_id, plataforma, COALESCE(track_id, '')
		 FROM mapeos
		 WHERE cancion_id IN (`+placeholders+`)
		   AND plataforma IN ('spotify', 'youtubeMusic', 'youtube')`, args...)
	if err != nil {
		return nil, err
	}
	defer mrows.Close()

	spMap := map[int64]string{}
	ytMap := map[int64]string{}
	for mrows.Next() {
		var cid int64
		var plat, tid string
		if err := mrows.Scan(&cid, &plat, &tid); err != nil {
			return nil, err
		}
		if tid == "" {
			continue
		}
		switch plat {
		case "spotify":
			spMap[cid] = tid
		case "youtubeMusic":
			ytMap[cid] = tid
		case "youtube":
			if ytMap[cid] == "" {
				ytMap[cid] = tid
			}
		}
	}
	if err := mrows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].SpotifyID = spMap[out[i].CancionID]
		out[i].YouTubeID = ytMap[out[i].CancionID]
	}
	return out, nil
}
