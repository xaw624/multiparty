package cifrado

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	pbkdf2Iteraciones = 210_000
	pbkdf2TamSal      = 16
	pbkdf2TamClave    = 32
)

// HashContrasena deriva un hash PBKDF2-HMAC-SHA256 con sal aleatoria.
func HashContrasena(contrasena string) (string, error) {
	if contrasena == "" {
		return "", errors.New("la contraseña está vacía")
	}
	sal := make([]byte, pbkdf2TamSal)
	if _, err := rand.Read(sal); err != nil {
		return "", err
	}
	clave, err := pbkdf2.Key(sha256.New, contrasena, sal, pbkdf2Iteraciones, pbkdf2TamClave)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2$sha256$%d$%s$%s",
		pbkdf2Iteraciones,
		base64.RawStdEncoding.EncodeToString(sal),
		base64.RawStdEncoding.EncodeToString(clave),
	), nil
}

// VerificarContrasena comprueba si contrasena coincide con el hash guardado.
func VerificarContrasena(hashGuardado, contrasena string) bool {
	partes := strings.Split(hashGuardado, "$")
	if len(partes) != 5 || partes[0] != "pbkdf2" || partes[1] != "sha256" {
		return false
	}
	iter, err := strconv.Atoi(partes[2])
	if err != nil || iter < 10_000 {
		return false
	}
	sal, err := base64.RawStdEncoding.DecodeString(partes[3])
	if err != nil || len(sal) == 0 {
		return false
	}
	esperada, err := base64.RawStdEncoding.DecodeString(partes[4])
	if err != nil || len(esperada) == 0 {
		return false
	}
	derivada, err := pbkdf2.Key(sha256.New, contrasena, sal, iter, len(esperada))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(derivada, esperada) == 1
}
