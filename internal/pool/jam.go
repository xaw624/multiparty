package pool

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// JamItem es una canción dentro de la sala Jam en vivo.
type JamItem struct {
	ID          int64
	CancionID   int64
	ISRC        string
	Titulo      string
	Artista     string
	DuracionMS  int
	PortadaURL  string
	AgregadaPor string
	Estado      string // pendiente, sonando, reproducida
	YouTubeID   string
	SpotifyID   string
	LinkURL     string
}

// JamEstado resume el estado sincronizado de la sala Jam de un grupo.
type JamEstado struct {
	GrupoID        int64
	Sonando        bool
	AutoPool       bool
	PosicionMS     int
	ActualizadoEn  time.Time
	ActualizadoPor string
	Actual         *JamItem
	Cola           []JamItem
	Historial      []JamItem
}

// PosicionEn calcula la posición real de reproducción en el instante ahora.
func (e JamEstado) PosicionEn(ahora time.Time) int {
	pos := e.PosicionMS
	if e.Sonando && e.Actual != nil && !e.ActualizadoEn.IsZero() {
		delta := int(ahora.Sub(e.ActualizadoEn).Milliseconds())
		if delta > 0 {
			pos += delta
		}
	}
	if pos < 0 {
		pos = 0
	}
	if e.Actual != nil && e.Actual.DuracionMS > 0 && pos > e.Actual.DuracionMS {
		pos = e.Actual.DuracionMS
	}
	return pos
}

// EstadoJam devuelve el estado actual de la Jam del grupo, con los links
// adaptados a la preferencia de plataforma del usuario.
func (s *Store) EstadoJam(ctx context.Context, grupoID, usuarioID int64) (JamEstado, error) {
	est := JamEstado{GrupoID: grupoID}

	var pref sql.NullString
	_ = s.db.QueryRowContext(ctx,
		`SELECT plataforma_links FROM miembros WHERE grupo_id = ? AND usuario_id = ?`,
		grupoID, usuarioID).Scan(&pref)

	var actualID sql.NullInt64
	var estadoSala, actualizadoStr string
	var posMS, autoPool int
	var por sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT j.item_actual_id, j.estado, j.posicion_ms, j.actualizado_en, u.nombre, j.auto_pool
		FROM jam_salas j
		LEFT JOIN usuarios u ON u.id = j.actualizado_por
		WHERE j.grupo_id = ?`, grupoID).
		Scan(&actualID, &estadoSala, &posMS, &actualizadoStr, &por, &autoPool)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return est, err
	}
	if err == nil {
		est.Sonando = estadoSala == "sonando"
		est.AutoPool = autoPool != 0
		est.PosicionMS = posMS
		est.ActualizadoPor = por.String
		if t, errT := time.Parse(time.RFC3339Nano, actualizadoStr); errT == nil {
			est.ActualizadoEn = t
		}
	}

	items, err := s.leerItemsJam(ctx, grupoID, pref.String)
	if err != nil {
		return est, err
	}
	for i := range items {
		it := items[i]
		switch {
		case actualID.Valid && it.ID == actualID.Int64:
			copia := it
			est.Actual = &copia
		case it.Estado == "pendiente":
			est.Cola = append(est.Cola, it)
		case it.Estado == "reproducida":
			est.Historial = append(est.Historial, it)
		}
	}
	// Mostrar solo las últimas 5 reproducidas, la más reciente primero.
	if len(est.Historial) > 5 {
		est.Historial = est.Historial[len(est.Historial)-5:]
	}
	for i, j := 0, len(est.Historial)-1; i < j; i, j = i+1, j-1 {
		est.Historial[i], est.Historial[j] = est.Historial[j], est.Historial[i]
	}
	return est, nil
}

func (s *Store) leerItemsJam(ctx context.Context, grupoID int64, pref string) ([]JamItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT q.id, q.cancion_id, COALESCE(c.isrc, ''), c.titulo, c.artista,
		       COALESCE(c.duracion_ms, 0), COALESCE(c.portada_url, ''),
		       u.nombre, q.estado
		FROM jam_cola q
		JOIN canciones c ON c.id = q.cancion_id
		JOIN usuarios u ON u.id = q.usuario_id
		WHERE q.grupo_id = ?
		ORDER BY q.orden ASC, q.id ASC`, grupoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []JamItem
	var cids []int64
	vistos := map[int64]bool{}
	for rows.Next() {
		var it JamItem
		if err := rows.Scan(&it.ID, &it.CancionID, &it.ISRC, &it.Titulo, &it.Artista,
			&it.DuracionMS, &it.PortadaURL, &it.AgregadaPor, &it.Estado); err != nil {
			return nil, err
		}
		items = append(items, it)
		if !vistos[it.CancionID] {
			vistos[it.CancionID] = true
			cids = append(cids, it.CancionID)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(cids) == 0 {
		return items, nil
	}

	// Cargar mapeos de las canciones presentes en la Jam.
	type mapa struct {
		urls map[string]string
		ids  map[string]string
	}
	porCancion := map[int64]*mapa{}
	placeholders := strings.Repeat("?,", len(cids))
	placeholders = placeholders[:len(placeholders)-1]
	args := make([]any, len(cids))
	for i, id := range cids {
		args[i] = id
	}
	mrows, err := s.db.QueryContext(ctx,
		`SELECT cancion_id, plataforma, COALESCE(track_id, ''), COALESCE(url, '')
		 FROM mapeos WHERE cancion_id IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer mrows.Close()
	for mrows.Next() {
		var cid int64
		var plat, tid, u string
		if err := mrows.Scan(&cid, &plat, &tid, &u); err != nil {
			return nil, err
		}
		m := porCancion[cid]
		if m == nil {
			m = &mapa{urls: map[string]string{}, ids: map[string]string{}}
			porCancion[cid] = m
		}
		if u != "" {
			m.urls[plat] = u
		}
		if tid != "" {
			m.ids[plat] = tid
		}
	}
	if err := mrows.Err(); err != nil {
		return nil, err
	}

	for i := range items {
		m := porCancion[items[i].CancionID]
		if m == nil {
			continue
		}
		if id := m.ids["youtubeEmbed"]; id != "" {
			items[i].YouTubeID = id
		} else if id := m.ids["youtubeMusic"]; id != "" {
			items[i].YouTubeID = id
		} else if id := m.ids["youtube"]; id != "" {
			items[i].YouTubeID = id
		}
		items[i].SpotifyID = m.ids["spotify"]
		items[i].LinkURL = elegirLink(m.urls, pref)
	}
	return items, nil
}

// JamAgregarCancion agrega una canción resuelta a la cola de la Jam. Si la
// sala no tenía canción activa, empieza a sonar de inmediato.
func (s *Store) JamAgregarCancion(ctx context.Context, grupoID, usuarioID int64, c CancionResuelta) (int64, error) {
	var itemID int64
	err := s.enTx(ctx, func(tx *sql.Tx) error {
		if _, _, err := miembroTx(ctx, tx, grupoID, usuarioID); err != nil {
			if errors.Is(err, ErrNoEncontrado) {
				return ErrNoPermitido
			}
			return err
		}
		cancionID, err := buscarOCrearCancion(ctx, tx, c)
		if err != nil {
			return err
		}
		var orden int
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(orden), 0) + 1 FROM jam_cola WHERE grupo_id = ?`, grupoID).
			Scan(&orden); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO jam_cola (grupo_id, cancion_id, usuario_id, orden, estado)
			VALUES (?, ?, ?, ?, 'pendiente')`, grupoID, cancionID, usuarioID, orden)
		if err != nil {
			return err
		}
		if itemID, err = res.LastInsertId(); err != nil {
			return err
		}
		return iniciarSiVaciaTx(ctx, tx, grupoID, usuarioID, itemID)
	})
	return itemID, err
}

// JamCargarDesdePool copia hasta limite canciones del orden común del grupo a
// la cola en vivo (omitiendo las que ya estén sonando o pendientes en la Jam).
func (s *Store) JamCargarDesdePool(ctx context.Context, grupoID, usuarioID int64, limite int) (int, error) {
	if limite <= 0 {
		limite = 20
	}
	var agregadas int
	err := s.enTx(ctx, func(tx *sql.Tx) error {
		if _, _, err := miembroTx(ctx, tx, grupoID, usuarioID); err != nil {
			if errors.Is(err, ErrNoEncontrado) {
				return ErrNoPermitido
			}
			return err
		}
		rows, err := tx.QueryContext(ctx, `
			SELECT a.cancion_id, a.usuario_id
			FROM orden o
			JOIN aportes a ON a.id = o.aporte_id
			WHERE o.grupo_id = ?
			  AND a.cancion_id NOT IN (
			      SELECT cancion_id FROM jam_cola
			      WHERE grupo_id = ? AND estado IN ('pendiente', 'sonando')
			  )
			ORDER BY o.posicion ASC
			LIMIT ?`, grupoID, grupoID, limite)
		if err != nil {
			return err
		}
		type par struct{ cancionID, uid int64 }
		var lista []par
		for rows.Next() {
			var p par
			if err := rows.Scan(&p.cancionID, &p.uid); err != nil {
				rows.Close()
				return err
			}
			lista = append(lista, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(lista) == 0 {
			return nil
		}

		var orden int
		if err := tx.QueryRowContext(ctx,
			`SELECT COALESCE(MAX(orden), 0) FROM jam_cola WHERE grupo_id = ?`, grupoID).
			Scan(&orden); err != nil {
			return err
		}
		var primeraID int64
		for _, p := range lista {
			orden++
			res, err := tx.ExecContext(ctx, `
				INSERT INTO jam_cola (grupo_id, cancion_id, usuario_id, orden, estado)
				VALUES (?, ?, ?, ?, 'pendiente')`, grupoID, p.cancionID, p.uid, orden)
			if err != nil {
				return err
			}
			id, _ := res.LastInsertId()
			if primeraID == 0 {
				primeraID = id
			}
			agregadas++
		}
		return iniciarSiVaciaTx(ctx, tx, grupoID, usuarioID, primeraID)
	})
	return agregadas, err
}

func iniciarSiVaciaTx(ctx context.Context, tx *sql.Tx, grupoID, usuarioID, candidatoID int64) error {
	var actual sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT item_actual_id FROM jam_salas WHERE grupo_id = ?`, grupoID).Scan(&actual)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && actual.Valid {
		return nil
	}
	ahora := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `UPDATE jam_cola SET estado = 'sonando' WHERE id = ?`, candidatoID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO jam_salas (grupo_id, item_actual_id, estado, posicion_ms, actualizado_en, actualizado_por)
		VALUES (?, ?, 'sonando', 0, ?, ?)
		ON CONFLICT (grupo_id) DO UPDATE SET
			item_actual_id = excluded.item_actual_id,
			estado = excluded.estado,
			posicion_ms = excluded.posicion_ms,
			actualizado_en = excluded.actualizado_en,
			actualizado_por = excluded.actualizado_por`,
		grupoID, candidatoID, ahora, usuarioID)
	return err
}

// JamControl ejecuta una acción de reproducción o cola en la sala Jam.
// Acciones: "play", "pause", "seek", "siguiente", "elegir", "quitar".
func (s *Store) JamControl(ctx context.Context, grupoID, usuarioID int64, accion string, posicionMS int, itemID, esperadoID int64) error {
	return s.enTx(ctx, func(tx *sql.Tx) error {
		if _, _, err := miembroTx(ctx, tx, grupoID, usuarioID); err != nil {
			if errors.Is(err, ErrNoEncontrado) {
				return ErrNoPermitido
			}
			return err
		}
		ahora := time.Now().UTC()
		ahoraStr := ahora.Format(time.RFC3339Nano)

		var actualID sql.NullInt64
		var estadoSala, actualizadoStr string
		var posBase, autoPool int
		err := tx.QueryRowContext(ctx, `
			SELECT item_actual_id, estado, posicion_ms, actualizado_en, auto_pool
			FROM jam_salas WHERE grupo_id = ?`, grupoID).
			Scan(&actualID, &estadoSala, &posBase, &actualizadoStr, &autoPool)
		if errors.Is(err, sql.ErrNoRows) {
			estadoSala = "pausada"
		} else if err != nil {
			return err
		}

		posActual := posBase
		if estadoSala == "sonando" && actualID.Valid {
			if t, errT := time.Parse(time.RFC3339Nano, actualizadoStr); errT == nil {
				if d := int(ahora.Sub(t).Milliseconds()); d > 0 {
					posActual += d
				}
			}
		}

		guardarSala := func(item any, estado string, pos int) error {
			_, err := tx.ExecContext(ctx, `
				INSERT INTO jam_salas (grupo_id, item_actual_id, estado, posicion_ms, actualizado_en, actualizado_por)
				VALUES (?, ?, ?, ?, ?, ?)
				ON CONFLICT (grupo_id) DO UPDATE SET
					item_actual_id = excluded.item_actual_id,
					estado = excluded.estado,
					posicion_ms = excluded.posicion_ms,
					actualizado_en = excluded.actualizado_en,
					actualizado_por = excluded.actualizado_por`,
				grupoID, item, estado, pos, ahoraStr, usuarioID)
			return err
		}

		switch accion {
		case "play":
			if !actualID.Valid {
				var sig int64
				err := tx.QueryRowContext(ctx, `
					SELECT id FROM jam_cola
					WHERE grupo_id = ? AND estado = 'pendiente'
					ORDER BY orden ASC, id ASC LIMIT 1`, grupoID).Scan(&sig)
				if errors.Is(err, sql.ErrNoRows) {
					return nil
				}
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `UPDATE jam_cola SET estado = 'sonando' WHERE id = ?`, sig); err != nil {
					return err
				}
				return guardarSala(sig, "sonando", 0)
			}
			if estadoSala == "sonando" {
				return nil
			}
			return guardarSala(actualID.Int64, "sonando", posBase)

		case "pause":
			if !actualID.Valid || estadoSala == "pausada" {
				return nil
			}
			return guardarSala(actualID.Int64, "pausada", posActual)

		case "seek":
			if !actualID.Valid {
				return nil
			}
			if posicionMS < 0 {
				posicionMS = 0
			}
			var dur int
			_ = tx.QueryRowContext(ctx, `
				SELECT COALESCE(c.duracion_ms, 0)
				FROM jam_cola q JOIN canciones c ON c.id = q.cancion_id
				WHERE q.id = ?`, actualID.Int64).Scan(&dur)
			if dur > 0 && posicionMS > dur {
				posicionMS = dur
			}
			return guardarSala(actualID.Int64, estadoSala, posicionMS)

		case "siguiente":
			if esperadoID != 0 && (!actualID.Valid || actualID.Int64 != esperadoID) {
				// Otro participante ya avanzó esta canción.
				return nil
			}
			if actualID.Valid {
				if _, err := tx.ExecContext(ctx, `UPDATE jam_cola SET estado = 'reproducida' WHERE id = ?`, actualID.Int64); err != nil {
					return err
				}
			}
			var sig int64
			err := tx.QueryRowContext(ctx, `
				SELECT id FROM jam_cola
				WHERE grupo_id = ? AND estado = 'pendiente'
				ORDER BY orden ASC, id ASC LIMIT 1`, grupoID).Scan(&sig)
			if errors.Is(err, sql.ErrNoRows) {
				if autoPool != 0 {
					autoID, okAuto, errAuto := siguienteDelPoolTx(ctx, tx, grupoID)
					if errAuto != nil {
						return errAuto
					}
					if okAuto {
						if _, err := tx.ExecContext(ctx, `UPDATE jam_cola SET estado = 'sonando' WHERE id = ?`, autoID); err != nil {
							return err
						}
						return guardarSala(autoID, "sonando", 0)
					}
				}
				return guardarSala(nil, "pausada", 0)
			}
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE jam_cola SET estado = 'sonando' WHERE id = ?`, sig); err != nil {
				return err
			}
			return guardarSala(sig, "sonando", 0)

		case "auto_pool":
			nuevo := 1
			if autoPool != 0 {
				nuevo = 0
			}
			var item any
			if actualID.Valid {
				item = actualID.Int64
			}
			_, err := tx.ExecContext(ctx, `
				INSERT INTO jam_salas (grupo_id, item_actual_id, estado, posicion_ms, actualizado_en, actualizado_por, auto_pool)
				VALUES (?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT (grupo_id) DO UPDATE SET
					auto_pool = excluded.auto_pool`,
				grupoID, item, estadoSala, posBase, ahoraStr, usuarioID, nuevo)
			return err

		case "elegir":
			var existe int64
			err := tx.QueryRowContext(ctx,
				`SELECT id FROM jam_cola WHERE id = ? AND grupo_id = ?`, itemID, grupoID).Scan(&existe)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNoEncontrado
			}
			if err != nil {
				return err
			}
			if actualID.Valid && actualID.Int64 != itemID {
				if _, err := tx.ExecContext(ctx, `UPDATE jam_cola SET estado = 'reproducida' WHERE id = ?`, actualID.Int64); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `UPDATE jam_cola SET estado = 'sonando' WHERE id = ?`, itemID); err != nil {
				return err
			}
			return guardarSala(itemID, "sonando", 0)

		case "quitar":
			res, err := tx.ExecContext(ctx,
				`DELETE FROM jam_cola WHERE id = ? AND grupo_id = ? AND estado = 'pendiente'`,
				itemID, grupoID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return ErrNoPermitido
			}
			return nil

		default:
			return ErrNoPermitido
		}
	})
}

// JamActualizarMapeos guarda enlaces nuevos descubiertos para una canción de la Jam.
func (s *Store) JamActualizarMapeos(ctx context.Context, cancionID int64, enlaces []Enlace) error {
	return s.enTx(ctx, func(tx *sql.Tx) error {
		return guardarEnlaces(ctx, tx, cancionID, enlaces)
	})
}

// siguienteDelPoolTx inserta en jam_cola la siguiente canción del pool del
// grupo (prefiriendo canciones que aún no han sonado en la Jam; si ya sonaron
// todas, elige la más antigua para mantener la música continua).
func siguienteDelPoolTx(ctx context.Context, tx *sql.Tx, grupoID int64) (int64, bool, error) {
	var cancionID, uid int64
	err := tx.QueryRowContext(ctx, `
		SELECT a.cancion_id, a.usuario_id
		FROM orden o
		JOIN aportes a ON a.id = o.aporte_id
		WHERE o.grupo_id = ?
		ORDER BY (
			SELECT COALESCE(MAX(q.id), 0)
			FROM jam_cola q
			WHERE q.grupo_id = o.grupo_id AND q.cancion_id = a.cancion_id
		) ASC, o.posicion ASC
		LIMIT 1`, grupoID).Scan(&cancionID, &uid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	var orden int
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(orden), 0) + 1 FROM jam_cola WHERE grupo_id = ?`, grupoID).
		Scan(&orden); err != nil {
		return 0, false, err
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO jam_cola (grupo_id, cancion_id, usuario_id, orden, estado)
		VALUES (?, ?, ?, ?, 'pendiente')`, grupoID, cancionID, uid, orden)
	if err != nil {
		return 0, false, err
	}
	id, err := res.LastInsertId()
	return id, err == nil, err
}

// JamCancionDeGrupo devuelve los datos básicos de una canción que pertenece a
// la Jam del grupo, o ErrNoEncontrado si no está en la Jam.
func (s *Store) JamCancionDeGrupo(ctx context.Context, grupoID, cancionID int64) (JamItem, error) {
	var it JamItem
	err := s.db.QueryRowContext(ctx, `
		SELECT c.id, COALESCE(c.isrc, ''), c.titulo, c.artista, COALESCE(c.duracion_ms, 0)
		FROM canciones c
		WHERE c.id = ?
		  AND EXISTS (SELECT 1 FROM jam_cola q WHERE q.grupo_id = ? AND q.cancion_id = c.id)`,
		cancionID, grupoID).Scan(&it.CancionID, &it.ISRC, &it.Titulo, &it.Artista, &it.DuracionMS)
	if errors.Is(err, sql.ErrNoRows) {
		return it, ErrNoEncontrado
	}
	return it, err
}

func elegirLink(urls map[string]string, pref string) string {
	if pref != "" && urls[pref] != "" {
		return urls[pref]
	}
	if urls["songlink"] != "" {
		return urls["songlink"]
	}
	for _, p := range []string{"spotify", "youtubeMusic", "youtube", "appleMusic", "deezer"} {
		if urls[p] != "" {
			return urls[p]
		}
	}
	for _, u := range urls {
		if u != "" {
			return u
		}
	}
	return ""
}
