package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"io"
	"log"
	"net/http"
	"onrune/internal/api"
	"onrune/internal/assist"
	"onrune/internal/engine"
	"onrune/internal/integration"
	"onrune/internal/postgres"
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
	adapterPath := flag.String("integrations", "", "operator integration bindings JSON")
	tenant := flag.String("integration-tenant", "", "only this tenant can use real integrations")
	local := flag.Bool("local-http-integrations", false, "allow loopback HTTP integration targets for development")
	migrate := flag.Bool("migrate", false, "apply PostgreSQL migrations and exit")
	probe := flag.String("probe", "", "exit after checking a local HTTP readiness URL")
	assistEndpoint := flag.String("assist-endpoint", "", "optional chat completions URL")
	assistModel := flag.String("assist-model", "", "model for optional field suggestions")
	assistTenant := flag.String("assist-tenant", "", "only this tenant can request model suggestions")
	assistLocal := flag.Bool("assist-local-http", false, "allow an explicit loopback HTTP model")
	authPath := flag.String("access-auth", os.Getenv("ONRUNE_ACCESS_AUTH_FILE"), "JSON configuration for signed access tokens")
	releaseTenant := flag.String("studio-release-tenant", "", "enable simulated Studio releases for this tenant")
	retentionReport := flag.Bool("retention-report", false, "enable tenant admin read-only retention preview")
	flag.Parse()
	if *probe != "" {
		c := http.Client{Timeout: 3 * time.Second}
		res, e := c.Get(*probe)
		if e != nil {
			log.Fatal("readiness probe failed")
		}
		res.Body.Close()
		if res.StatusCode != 200 {
			log.Fatal("not ready")
		}
		return
	}
	var ready func(context.Context) error
	var store api.Store = api.NewMemory()
	dsn, err := databaseURL(os.Getenv("ONRUNE_DATABASE_URL"), os.Getenv("ONRUNE_DATABASE_URL_FILE"))
	if err != nil {
		log.Fatal(err)
	}
	if dsn != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		db, e := postgres.Open(ctx, dsn)
		if e != nil {
			log.Fatal("cannot connect to PostgreSQL")
		}
		defer db.Pool.Close()
		if *migrate {
			if e := db.Migrate(ctx); e != nil {
				log.Fatal("migration failed")
			}
			cancel()
			return
		}
		cancel()
		store = db
		ready = db.Ready
	} else if *migrate {
		log.Fatal("PostgreSQL connection required for migrations")
	}

	b, e := os.ReadFile(*path)
	if e != nil {
		log.Fatal(e)
	}
	m, e := engine.Load(strings.NewReader(string(b)))
	if e != nil {
		log.Fatal(e)
	}
	var tokens map[string]api.Identity
	var access *api.AccessTokens
	rawTokens := os.Getenv("ONRUNE_TOKENS")
	if *authPath != "" {
		if rawTokens != "" {
			log.Fatal("configure either signed access tokens or demo tokens, not both")
		}
		f, err := os.Open(*authPath)
		if err != nil {
			log.Fatal("cannot open signed access configuration")
		}
		access, err = api.LoadAccessTokens(f)
		f.Close()
		if err != nil {
			log.Fatal(err)
		}
	} else {
		if !*sim {
			log.Fatal("signed access configuration required outside demo mode")
		}
		if e = json.Unmarshal([]byte(rawTokens), &tokens); e != nil || len(tokens) == 0 {
			log.Fatal("ONRUNE_TOKENS must contain an operator-provisioned demo token map")
		}
		for k, v := range tokens {
			if len(k) < 32 || len(k) > 512 || v.Tenant == "" || v.User == "" {
				log.Fatal("invalid demo token configuration")
			}
		}
	}
	h := sha256.New()
	h.Write(b)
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
	if *adapterPath != "" {
		if *tenant == "" {
			log.Fatal("real integrations require -integration-tenant")
		}
		if _, ok := store.(*postgres.Store); !ok {
			log.Fatal("real integrations require PostgreSQL")
		}
		if *sim {
			log.Fatal("demo and real integrations are mutually exclusive")
		}
		data, e := os.ReadFile(*adapterPath)
		if e != nil {
			log.Fatal(e)
		}
		var cfg struct {
			Origins  []string
			Bindings map[string]integration.Binding
		}
		d := json.NewDecoder(strings.NewReader(string(data)))
		d.DisallowUnknownFields()
		if d.Decode(&cfg) != nil || d.Decode(new(any)) != io.EOF {
			log.Fatal("invalid integration config")
		}
		a := integration.Adapter{Origins: cfg.Origins, Bindings: cfg.Bindings, Lookup: os.Getenv, LocalHTTP: *local}
		if e := a.Validate(); e != nil {
			log.Fatal(e)
		}
		known := map[string]bool{}
		for _, c := range m.Capabilities {
			known[c.ID] = true
			if _, ok := cfg.Bindings[c.ID]; ok && !c.Approval {
				log.Fatal("real bindings require human approval in manifest")
			}
		}
		for k := range cfg.Bindings {
			if !known[k] {
				log.Fatal("integration binding does not match a manifest capability")
			}
		}
		rt.Policy = a
		rt.Executor = a
		rt.Verifier = a
		rt.Reconciler = a
		h.Write(data)
	}
	if *sim {
		h.Write([]byte(":simulated"))
	}

	var assistance *api.Assistance
	if *assistEndpoint != "" || *assistModel != "" || *assistTenant != "" || *assistLocal {
		p := assist.Compatible{Endpoint: *assistEndpoint, Model: *assistModel, Token: os.Getenv("ONRUNE_ASSIST_TOKEN"), AllowLoopbackHTTP: *assistLocal}
		if *assistTenant == "" || p.Validate() != nil {
			log.Fatal("invalid field-assistance configuration")
		}
		assistance = &api.Assistance{Tenant: *assistTenant, Provider: p}
	}

	var studioReleases *api.Releases
	if *releaseTenant != "" {
		db, ok := store.(*postgres.Store)
		if !ok || !*sim || *adapterPath != "" {
			log.Fatal("Studio releases require demo mode with PostgreSQL and no external integrations")
		}
		studioReleases = &api.Releases{Tenant: *releaseTenant, Store: db}
		ready = func(ctx context.Context) error {
			if err := db.Ready(ctx); err != nil {
				return err
			}
			return db.ReleasesReady(ctx)
		}
	}

	var retention api.RetentionStore
	if *retentionReport {
		db, ok := store.(*postgres.Store)
		if !ok {
			log.Fatal("retention preview requires PostgreSQL")
		}
		retention = db
		priorReady := ready
		ready = func(ctx context.Context) error {
			if err := priorReady(ctx); err != nil {
				return err
			}
			return db.RetentionReady(ctx)
		}
	}

	metrics, err := loadMetrics(os.Getenv("ONRUNE_METRICS_TOKEN_FILE"))
	if err != nil {
		log.Fatal(err)
	}
	apiHandler := (&api.Server{Metrics: metrics, Store: store, Retention: retention, Releases: studioReleases, Assistance: assistance, Ready: ready, Projects: map[string]api.Project{"default": {Tenant: *tenant, Runtime: rt, Revision: hex.EncodeToString(h.Sum(nil)), Simulation: *sim}}, Tokens: tokens, Access: access}).Handler()
	apiHandler = metrics.Observe(apiHandler)
	routes := http.NewServeMux()
	if metrics != nil {
		routes.Handle("GET /metrics", metrics)
	}
	routes.Handle("/v1/", apiHandler)
	routes.Handle("/healthz", apiHandler)
	routes.Handle("/readyz", apiHandler)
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
