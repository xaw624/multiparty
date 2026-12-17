-- Auto-relleno automático de la cola Jam desde el pool del grupo.
ALTER TABLE jam_salas ADD COLUMN auto_pool INTEGER NOT NULL DEFAULT 0;
