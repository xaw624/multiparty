-- Modo Jam en vivo: sala sincronizada y cola compartida por grupo.

CREATE TABLE jam_salas (
    grupo_id       INTEGER PRIMARY KEY REFERENCES grupos(id) ON DELETE CASCADE,
    item_actual_id INTEGER,
    estado         TEXT NOT NULL DEFAULT 'pausada' CHECK (estado IN ('sonando', 'pausada')),
    posicion_ms    INTEGER NOT NULL DEFAULT 0,
    actualizado_en TEXT NOT NULL,
    actualizado_por INTEGER REFERENCES usuarios(id)
);

CREATE TABLE jam_cola (
    id          INTEGER PRIMARY KEY,
    grupo_id    INTEGER NOT NULL REFERENCES grupos(id) ON DELETE CASCADE,
    cancion_id  INTEGER NOT NULL REFERENCES canciones(id),
    usuario_id  INTEGER NOT NULL REFERENCES usuarios(id),
    orden       INTEGER NOT NULL,
    estado      TEXT NOT NULL DEFAULT 'pendiente' CHECK (estado IN ('pendiente', 'sonando', 'reproducida')),
    agregado_en TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE INDEX jam_cola_grupo ON jam_cola (grupo_id, estado, orden);
