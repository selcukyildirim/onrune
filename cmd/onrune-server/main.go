package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"onrune/internal/api"
	"onrune/internal/engine"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	path := flag.String("manifest", "examples/crm.json", "operator manifest")
	web := flag.String("web", "", "static web build directory")
	sim := flag.Bool("demo", false, "explicitly enable simulated actions")
	flag.Parse()
	b, e := os.ReadFile(*path)
	if e != nil {
		log.Fatal(e)
	}
	m, e := engine.Load(strings.NewReader(string(b)))
	if e != nil {
		log.Fatal(e)
	}
	var tokens map[string]api.Identity
	if e = json.Unmarshal([]byte(os.Getenv("ONRUNE_TOKENS")), &tokens); e != nil || len(tokens) == 0 {
		log.Fatal("ONRUNE_TOKENS must contain an operator-provisioned token map")
	}
	for k, v := range tokens {
		if len(k) < 32 || len(k) > 512 || v.Tenant == "" || v.User == "" {
			log.Fatal("invalid token configuration")
		}
	}
	sum := sha256.Sum256(b)
	rt := engine.Runtime{Manifest: m}
	if *sim {
		a := engine.Allowlist{}
		for _, c := range m.Capabilities {
			a[c.ID] = true
		}
		d := engine.Demo{Manifest: m}
		rt.Policy = a
		rt.Executor = d
		rt.Verifier = d
	}
	apiHandler := (&api.Server{Store: api.NewMemory(), Projects: map[string]api.Project{"default": {Runtime: rt, Revision: hex.EncodeToString(sum[:]), Simulation: *sim}}, Tokens: tokens}).Handler()
	routes := http.NewServeMux()
	routes.Handle("/v1/", apiHandler)
	routes.Handle("/healthz", apiHandler)
	if *web != "" {
		routes.Handle("/", http.FileServer(http.Dir(*web)))
	}
	server := &http.Server{Addr: *addr, Handler: routes, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()
	log.Printf("Onrune listening on %s (simulation=%t)", *addr, *sim)
	if e = server.ListenAndServe(); e != nil && e != http.ErrServerClosed {
		log.Fatal(e)
	}
}
