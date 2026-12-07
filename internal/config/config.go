// Package config lee la configuración desde variables de entorno.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr          string         // dirección de escucha, p. ej. ":9098"
	DataDir       string         // carpeta con la base de datos y los vídeos
	SiteName      string         // nombre inicial de la web (luego se cambia en Ajustes)
	CookieSecure  string         // "auto" (según HTTP/HTTPS), "true" o "false"
	TrustProxy    string         // "auto" (proxies en red local), "true" o "false"
	Location      *time.Location // zona horaria para mostrar fechas
	MaxUploadSize int64          // bytes
	KeepOriginals bool           // guardar el archivo original tras convertirlo
	FFmpegPreset  string         // preset de libx264
	SessionTTL    time.Duration  // inactividad máxima de una sesión
	AdminUser     string         // admin inicial (solo si no existe ninguno)
	AdminPassword string
}

func Load() (Config, error) {
	c := Config{
		Addr:          env("ADDR", ":9098"),
		DataDir:       env("DATA_DIR", "./data"),
		SiteName:      strings.TrimSpace(os.Getenv("SITE_NAME")),
		CookieSecure:  envMode("COOKIE_SECURE"),
		TrustProxy:    envMode("TRUST_PROXY"),
		KeepOriginals: envBool("KEEP_ORIGINALS", true),
		FFmpegPreset:  env("FFMPEG_PRESET", "veryfast"),
		AdminUser:     strings.TrimSpace(os.Getenv("ADMIN_USER")),
		AdminPassword: os.Getenv("ADMIN_PASSWORD"),
	}

	tz := env("TZ", "Europe/Madrid")
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return c, fmt.Errorf("TZ no válida %q: %w", tz, err)
	}
	c.Location = loc

	gb, err := strconv.ParseFloat(env("MAX_UPLOAD_GB", "20"), 64)
	if err != nil || gb <= 0 {
		return c, fmt.Errorf("MAX_UPLOAD_GB no válido")
	}
	c.MaxUploadSize = int64(gb * (1 << 30))

	days, err := strconv.Atoi(env("SESSION_DAYS", "30"))
	if err != nil || days <= 0 {
		return c, fmt.Errorf("SESSION_DAYS no válido")
	}
	c.SessionTTL = time.Duration(days) * 24 * time.Hour

	switch c.FFmpegPreset {
	case "ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow":
	default:
		return c, fmt.Errorf("FFMPEG_PRESET no válido: %q", c.FFmpegPreset)
	}
	return c, nil
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// envMode devuelve "true", "false" o "auto" (si no está definida o no se reconoce).
func envMode(key string) string {
	if os.Getenv(key) == "" {
		return "auto"
	}
	if envBool(key, false) {
		return "true"
	}
	if !envBool(key, true) {
		return "false"
	}
	return "auto"
}

func envBool(key string, def bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "si", "sí", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}
