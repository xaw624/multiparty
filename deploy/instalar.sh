#!/usr/bin/env bash
# Instala o actualiza Multiparty como servicio systemd en un servidor Linux.
# Uso:
#   sudo ./deploy/instalar.sh [ruta-al-binario]
# Si no se pasa binario, compila desde el código fuente (requiere Go 1.26+).
set -euo pipefail

if [[ "${EUID}" -ne 0 ]]; then
  echo "Ejecuta este script con sudo: sudo $0 [binario]" >&2
  exit 1
fi

DIR_REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BINARIO="${1:-}"

if [[ -z "${BINARIO}" ]]; then
  if ! command -v go >/dev/null 2>&1; then
    echo "No se encontró 'go' y no pasaste un binario precompilado." >&2
    echo "Compila en tu PC (make build-arm64 o make build-amd64) y pásalo como argumento." >&2
    exit 1
  fi
  echo "Compilando Multiparty desde ${DIR_REPO}..."
  BINARIO="$(mktemp)"
  trap 'rm -f "${BINARIO}"' EXIT
  (cd "${DIR_REPO}" && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${BINARIO}" ./cmd/multiparty)
fi

if ! id -u multiparty >/dev/null 2>&1; then
  useradd --system --home /var/lib/multiparty --shell /usr/sbin/nologin multiparty
fi

install -m 755 "${BINARIO}" /usr/local/bin/multiparty
install -d -m 750 -o root -g multiparty /etc/multiparty
install -d -m 750 -o multiparty -g multiparty /var/lib/multiparty /var/lib/multiparty/respaldos

if [[ ! -f /etc/multiparty/env ]]; then
  SECRET="$(openssl rand -base64 32)"
  CLAVE="$(openssl rand -base64 32)"
  cat >/etc/multiparty/env <<EOF
# Configuración de producción de Multiparty.
MULTIPARTY_SECRET=${SECRET}
MULTIPARTY_CLAVE_TOKENS=${CLAVE}
MULTIPARTY_BASE_URL=https://multiparty.tu-dominio.com
MULTIPARTY_PAIS=MX
GOOGLE_CLIENT_ID=
GOOGLE_CLIENT_SECRET=
SPOTIFY_CLIENT_ID=
SPOTIFY_CLIENT_SECRET=
EOF
  chown root:multiparty /etc/multiparty/env
  chmod 640 /etc/multiparty/env
  echo "Se creó /etc/multiparty/env con secretos nuevos. Edítalo con tu URL y credenciales:"
  echo "  sudo nano /etc/multiparty/env"
fi

cp "${DIR_REPO}/deploy/multiparty.service" /etc/systemd/system/
cp "${DIR_REPO}/deploy/multiparty-respaldo.service" /etc/systemd/system/
cp "${DIR_REPO}/deploy/multiparty-respaldo.timer" /etc/systemd/system/

systemctl daemon-reload
systemctl enable --now multiparty-respaldo.timer
systemctl enable multiparty
systemctl restart multiparty

echo "Listo. Estado del servicio:"
systemctl --no-pager --full status multiparty | head -n 15
echo ""
echo "Comprobación local: curl -s http://127.0.0.1:8080/healthz"
