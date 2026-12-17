-- Autenticación propia por correo y contraseña.
-- Las columnas son NULL para conservar compatibilidad con usuarios previos.

ALTER TABLE usuarios ADD COLUMN email TEXT;
ALTER TABLE usuarios ADD COLUMN password_hash TEXT;

CREATE UNIQUE INDEX usuarios_email ON usuarios (email) WHERE email IS NOT NULL;
