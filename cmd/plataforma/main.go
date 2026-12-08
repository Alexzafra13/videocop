// Plataforma privada de vídeos: un único ejecutable con la web, el panel y la conversión.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // zonas horarias incluidas en el ejecutable

	"plataforma/internal/config"
	"plataforma/internal/server"
	"plataforma/internal/store"
	"plataforma/internal/transcode"
)

const usage = `Uso:
  (sin configuración: abre http://IP-del-servidor:9098 y sigue el asistente)

  plataforma                     arranca el servidor
  plataforma reset-admin USUARIO crea el administrador USUARIO o le pone una contraseña nueva
                                 (y le quita la verificación en dos pasos, si la tenía)
  plataforma backup DESTINO      copia la base de datos a DESTINO (con el servidor en marcha)
`

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Configuración no válida:", err)
		os.Exit(2)
	}
	args := os.Args[1:]
	if len(args) > 0 {
		if err := runCommand(cfg, args); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(cfg, log); err != nil {
		log.Error("el servidor se ha detenido", "err", err)
		os.Exit(1)
	}
}

func openStore(cfg config.Config) (*store.Store, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, err
	}
	return store.Open(filepath.Join(cfg.DataDir, "plataforma.db"))
}

func runCommand(cfg config.Config, args []string) error {
	switch args[0] {
	case "reset-admin":
		if len(args) != 2 {
			return errors.New("indica el nombre de usuario: plataforma reset-admin USUARIO")
		}
		st, err := openStore(cfg)
		if err != nil {
			return err
		}
		defer st.Close()
		password := store.RandomToken(12)
		u, err := st.GetUserByUsername(args[1])
		switch {
		case err == nil && !u.IsAdmin:
			return fmt.Errorf("%q no es un administrador (es una cuenta de suscriptor o colaborador)", args[1])
		case err == nil:
			if err := st.SetPassword(u.ID, password); err != nil {
				return err
			}
			if u.TOTPOn {
				if err := st.DisableTOTP(u.ID); err != nil {
					return err
				}
				fmt.Println("Verificación en dos pasos desactivada: vuelve a activarla en Tu cuenta.")
			}
		case errors.Is(err, store.ErrNotFound):
			if _, err := st.CreateUser(args[1], password, true, time.Time{}); err != nil {
				return err
			}
		default:
			return err
		}
		fmt.Printf("Administrador: %s\nContraseña:    %s\n", args[1], password)
		return nil
	case "backup":
		if len(args) != 2 {
			return errors.New("indica el archivo de destino: plataforma backup /data/copia.db")
		}
		st, err := openStore(cfg)
		if err != nil {
			return err
		}
		defer st.Close()
		if err := st.Backup(args[1]); err != nil {
			return err
		}
		fmt.Println("Copia guardada en", args[1])
		return nil
	case "-h", "--help", "help":
		fmt.Print(usage)
		return nil
	}
	fmt.Print(usage)
	return fmt.Errorf("orden desconocida %q", args[0])
}

func run(cfg config.Config, log *slog.Logger) error {
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			return fmt.Errorf("no se encuentra %s: instálalo o usa la imagen de Docker", bin)
		}
	}
	if err := transcode.PrepareDirs(cfg.DataDir); err != nil {
		return err
	}
	st, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer st.Close()

	if err := bootstrapAdmin(cfg, st, log); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	worker := transcode.New(st, cfg.DataDir, cfg.FFmpegPreset, cfg.KeepOriginals, log)
	worker.Start(ctx)

	srv, err := server.New(cfg, st, worker, log)
	if err != nil {
		return err
	}
	go srv.RunCleanup(ctx)
	go srv.RunNotifier(ctx)

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		// Sin ReadTimeout/WriteTimeout globales: las subidas de varios GB y los
		// segmentos de vídeo pueden tardar más que cualquier límite razonable.
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("servidor en marcha", "addr", cfg.Addr, "datos", cfg.DataDir)
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		log.Info("apagando…")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		httpServer.Shutdown(shutdownCtx)
	}
	return nil
}

// bootstrapAdmin crea el administrador inicial a partir de ADMIN_USER y ADMIN_PASSWORD
// si todavía no hay ninguno.
func bootstrapAdmin(cfg config.Config, st *store.Store, log *slog.Logger) error {
	n, err := st.CountAdmins()
	if err != nil || n > 0 {
		return err
	}
	if cfg.AdminUser == "" || cfg.AdminPassword == "" {
		log.Info("primer arranque: abre la web en el navegador para crear tu cuenta de administrador", "puerto", cfg.Addr)
		return nil
	}
	if len(cfg.AdminPassword) < 10 || strings.EqualFold(cfg.AdminPassword, "cambia-esto") {
		return errors.New("ADMIN_PASSWORD debe tener al menos 10 caracteres y no puede ser el valor de ejemplo")
	}
	if _, err := st.CreateUser(cfg.AdminUser, cfg.AdminPassword, true, time.Time{}); err != nil {
		return fmt.Errorf("creando el administrador: %w", err)
	}
	log.Info("administrador creado", "usuario", cfg.AdminUser)
	return nil
}
