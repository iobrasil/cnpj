// Command server serves the registry, supplier screening and MCP locally.
package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/iobrasil/cnpj/internal/demo"
	"github.com/iobrasil/cnpj/internal/lookup"
	"github.com/iobrasil/cnpj/internal/mcpserver"
	"github.com/iobrasil/cnpj/internal/registry"
	"github.com/iobrasil/cnpj/internal/screening"
	"github.com/iobrasil/cnpj/internal/search"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	sample := flag.Bool("demo", false, "usar dados fictícios em um diretório temporário isolado")
	addr := flag.String("addr", "127.0.0.1:8080", "endereço de loopback e porta")
	data := flag.String("data", "data", "diretório da base publicada pelo importador")
	flag.Parse()
	if flag.NArg() != 0 || *data == "" {
		return errors.New("use -data DIR e -addr IP:PORTA")
	}
	dir, err := filepath.Abs(*data)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *sample {
		if *data != "data" {
			return errors.New("use -demo sem -data")
		}
		dir, err = os.MkdirTemp("", "iobrasil-demo-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		if err := demo.Seed(ctx, dir); err != nil {
			return err
		}
		log.Print("Demonstração com dados fictícios. Consulte ", demo.Alpha, " ou ", demo.Head)
	}
	return serve(ctx, *addr, dir, os.Getenv("CNPJ_TOKEN"))
}

// Local-only service. The optional token is read from the environment to keep
// it out of process arguments. This executable never starts a public tunnel.
func serve(ctx context.Context, addr, dir, token string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("use um IP de loopback, por exemplo 127.0.0.1:8080")
	}
	if token != "" && (strings.ContainsAny(token, " \r\n\t") || len(token) < 24) {
		return errors.New("CNPJ_TOKEN deve conter pelo menos 24 caracteres sem espaços")
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	srv := &http.Server{
		Handler:           handler(dir, token),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      35 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	log.Printf("IOBrasil em http://%s (MCP em /mcp, prontidão em /readyz)", listener.Addr())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(end); err != nil {
			return err
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func response(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func localHost(authority string) bool {
	host, _, err := net.SplitHostPort(authority)
	if err != nil {
		host = strings.Trim(authority, "[]")
	}
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

func handler(dir, token string) http.Handler {
	mux := http.NewServeMux()
	lookup.Register(mux, dir)
	search.Register(mux, dir)
	screening.Register(mux, dir)
	mux.Handle("/mcp", mcpserver.New(dir))
	mux.HandleFunc("GET /app.css", webAsset("app.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /app.js", webAsset("app.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		snap, err := registry.Open(r.Context(), dir)
		if err != nil {
			response(w, http.StatusServiceUnavailable, map[string]string{"erro": "fonte_indisponivel", "mensagem": "Importe uma competência para iniciar as consultas."})
			return
		}
		defer snap.Close()
		response(w, http.StatusOK, snap.Meta)
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Vary", "Accept")
		if strings.Contains(r.Header.Get("Accept"), "text/html") {
			webAsset("index.html", "text/html; charset=utf-8")(w, r)
			return
		}
		response(w, http.StatusOK, map[string]any{
			"servico": "IOBrasil CNPJ",
			"rotas":   []string{"GET /readyz", "GET /v1/cnpj/{cnpj}", "GET /v1/empresas?uf=SP", "GET /v1/cnpj/{cnpj}/dossie", "POST /v1/triagem", "POST /mcp"},
		})
	})
	api := http.MaxBytesHandler(mux, 1<<20)
	// Bound concurrent queries before opening a file or constructing a batch.
	slots := make(chan struct{}, 32)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if !localHost(r.Host) || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host) {
			response(w, 403, map[string]string{"erro": "origem_nao_permitida"})
			return
		}
		if r.URL.Path == "/healthz" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			response(w, 200, map[string]string{"status": "ok"})
			return
		}
		if token != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="cnpj"`)
			response(w, 401, map[string]string{"erro": "nao_autorizado"})
			return
		}
		if r.ContentLength > 1<<20 {
			response(w, 413, map[string]string{"erro": "corpo_muito_grande"})
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.Header().Set("Retry-After", "1")
			response(w, 429, map[string]string{"erro": "muitas_consultas"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		api.ServeHTTP(w, r.WithContext(ctx))
	})
}
