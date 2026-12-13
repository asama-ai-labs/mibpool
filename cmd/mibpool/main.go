// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/alecthomas/kingpin/v2"
	"github.com/prometheus/common/promslog"
	"github.com/prometheus/common/promslog/flag"
	"github.com/prometheus/snmp_exporter/collector"
	"github.com/prometheus/snmp_exporter/config"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
	"github.com/asama-ai-labs/mibpool/internal/discover"
	"github.com/asama-ai-labs/mibpool/internal/normalize"
	"github.com/asama-ai-labs/mibpool/internal/promutil"
	"github.com/asama-ai-labs/mibpool/internal/scrape"
	"github.com/asama-ai-labs/mibpool/internal/targets"
)

var (
	configFiles   = kingpin.Flag("config.file", "SNMP exporter config file(s)").Default("deploy/snmp_telemetry.yml").Strings()
	normalizeDir  = kingpin.Flag("normalize.dir", "Directory containing normalize YAML packs").Default("deploy/normalize").String()
	targetsFile   = kingpin.Flag("targets.file", "Host to auth mapping YAML (optional)").Default("deploy/targets.yaml").String()
	listenAddress = kingpin.Flag("web.listen-address", "Address to listen on").Default(":9116").String()
	concurrency   = kingpin.Flag("snmp.concurrency", "Parallel SNMP module workers").Default("1").Int()
	expandEnvVars = kingpin.Flag("config.expand-environment-variables", "Expand env vars in config").Default("false").Bool()

	credentialFlags = credentials.AddFlags(kingpin.CommandLine)
)

type vendorResolver interface {
	Resolve(ctx context.Context, target, authName string, auth *config.Auth, vendorOverride string) (discover.Result, error)
}

type SafeConfig struct {
	sync.RWMutex
	C *config.Config
}

func (sc *SafeConfig) Reload(logger *slog.Logger, files []string) error {
	conf, err := config.LoadFile(logger, files, *expandEnvVars)
	if err != nil {
		return err
	}
	sc.Lock()
	sc.C = conf
	sc.Unlock()
	return nil
}

type server struct {
	logger      *slog.Logger
	sc          *SafeConfig
	catalog     *normalize.Catalog
	engine      *normalize.Engine
	resolver    vendorResolver
	targets     *targets.Map
	credentials credentials.Provider
	metrics     collector.Metrics
	helpText    map[string]string
	kinds       map[string]string
}

func main() {
	promslogConfig := &promslog.Config{}
	flag.AddFlags(kingpin.CommandLine, promslogConfig)
	kingpin.Parse()
	logger := promslog.New(promslogConfig)

	catalog, err := normalize.LoadDir(*normalizeDir)
	if err != nil {
		logger.Error("failed to load normalize packs", "err", err)
		os.Exit(1)
	}
	engine := normalize.NewEngine(catalog)

	sc := &SafeConfig{}
	if err := sc.Reload(logger, *configFiles); err != nil {
		logger.Error("failed to load snmp config", "err", err)
		os.Exit(1)
	}

	var (
		targetMap   *targets.Map
		fileCreds   credentials.Raw
		fileSecrets map[*config.Auth]credentials.FileSecrets
	)
	if *targetsFile != "" {
		loaded, err := targets.LoadFile(*targetsFile)
		if err != nil {
			if os.IsNotExist(err) {
				logger.Error("targets file not found", "file", *targetsFile)
			} else {
				logger.Error("failed to load targets config", "file", *targetsFile, "err", err)
			}
			os.Exit(1)
		}
		targetMap = loaded.Map
		fileCreds = loaded.Credentials
		fileSecrets = loaded.Secrets
		if len(loaded.Auths) > 0 {
			sc.Lock()
			sc.C.Auths = loaded.Auths
			sc.Unlock()
		}
		logger.Info("loaded target auth mappings", "file", *targetsFile, "hosts", targetMap.HostCount(), "auths", len(loaded.Auths))
	}
	sc.RLock()
	authCount := len(sc.C.Auths)
	auths := sc.C.Auths
	sc.RUnlock()
	if authCount == 0 {
		logger.Error("no SNMP auth profiles; define auths in the targets file")
		os.Exit(1)
	}
	selection, err := credentials.Resolve(fileCreds, credentialFlags.Overrides(), auths)
	if err != nil {
		logger.Error("invalid credential configuration", "err", err)
		os.Exit(1)
	}
	var defaultAuth *config.Auth
	if targetMap != nil {
		if name := targetMap.DefaultAuth(); name != "" {
			defaultAuth = auths[name]
		}
	}
	credProviderClient, err := credentials.Open(context.Background(), selection, credentials.Deps{
		Auths:       auths,
		DefaultAuth: defaultAuth,
		Secrets:     fileSecrets,
		Logger:      logger,
	})
	if err != nil {
		logger.Error("invalid credential configuration", "err", err)
		os.Exit(1)
	}
	logger.Info("credential provider selected", "provider", selection.Name)

	srv := &server{
		logger:      logger,
		sc:          sc,
		catalog:     catalog,
		engine:      engine,
		resolver:    discover.NewResolver(catalog),
		targets:     targetMap,
		credentials: credProviderClient,
		metrics:     scrape.NewMetrics(),
		helpText:    mergeHelp(buildHelp(catalog), scrape.MetaHelp()),
		kinds:       buildKinds(catalog),
	}

	http.HandleFunc("/snmp", srv.handleSNMP)
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("mibpool\n"))
	})
	logger.Info("starting mibpool", "listen", *listenAddress, "normalize", *normalizeDir)
	httpSrv := &http.Server{
		Addr:              *listenAddress,
		ReadHeaderTimeout: 5 * time.Second,
	}
	if err := httpSrv.ListenAndServe(); err != nil {
		logger.Error("server failed", "err", err)
		os.Exit(1)
	}
}

func mergeHelp(parts ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, p := range parts {
		for k, v := range p {
			out[k] = v
		}
	}
	return out
}

func buildHelp(c *normalize.Catalog) map[string]string {
	out := map[string]string{}
	for name, def := range c.Metrics {
		if h := strings.TrimSpace(def.Help); h != "" {
			out[name] = h
		}
	}
	return out
}

func buildKinds(c *normalize.Catalog) map[string]string {
	out := map[string]string{}
	for name, def := range c.Metrics {
		if def.Kind != "" {
			out[name] = def.Kind
		}
	}
	return out
}

func (s *server) handleSNMP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	q := r.URL.Query()
	target := q.Get("target")
	if target == "" {
		http.Error(w, "'target' parameter must be specified", http.StatusBadRequest)
		return
	}
	authName := q.Get("auth")
	if authName == "" {
		if s.targets == nil {
			http.Error(w, "'auth' parameter must be specified (or configure --targets.file)", http.StatusBadRequest)
			return
		}
		var err error
		authName, err = s.targets.AuthFor(target)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	clientModule := q.Get("module")
	if clientModule == "" {
		http.Error(w, "'module' parameter must be specified (telemetry|inventory|pcie)", http.StatusBadRequest)
		return
	}
	doNormalize := q.Get("normalize") != "false"

	vendorOverride := q.Get("vendor")

	s.sc.RLock()
	auth, ok := s.sc.C.Auths[authName]
	if !ok {
		s.sc.RUnlock()
		http.Error(w, fmt.Sprintf("unknown auth %q in snmp config", authName), http.StatusBadRequest)
		return
	}
	s.sc.RUnlock()

	var err error
	auth, err = s.prepareAuth(r.Context(), credentials.Subject{
		Target:       target,
		Hostname:     q.Get("hostname"),
		SerialNumber: q.Get("serialnumber"),
	}, auth)
	if err != nil {
		if s.logger != nil {
			logCredentialFailure(s.logger, err)
		}
		writeAuthError(w, err)
		return
	}

	resolved, err := s.resolver.Resolve(r.Context(), target, authName, auth, vendorOverride)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	vendorID := resolved.VendorID

	snmpModule, err := s.catalog.SNMPModule(vendorID, clientModule)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.sc.RLock()
	module, ok := s.sc.C.Modules[snmpModule]
	if !ok {
		s.sc.RUnlock()
		http.Error(w, fmt.Sprintf("unknown snmp module %q", snmpModule), http.StatusBadRequest)
		return
	}
	s.sc.RUnlock()

	raw, err := scrape.Gather(
		r.Context(),
		target,
		authName,
		auth,
		[]*collector.NamedModule{collector.NewNamedModule(snmpModule, module)},
		s.logger,
		s.metrics,
		*concurrency,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	appendMeta := func(series []promutil.Series) []promutil.Series {
		total := time.Since(start)
		return scrape.AppendMeta(series, raw, clientModule, snmpModule, vendorID, total)
	}

	if !doNormalize {
		s.writeSeries(w, appendMeta(raw))
		return
	}

	identity := discover.MergeIdentity(resolved.Identity, normalize.ExtractIdentity(raw))
	out, err := s.engine.Normalize(normalize.Request{
		VendorID:     vendorID,
		ClientModule: clientModule,
		Identity:     identity,
		Raw:          raw,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.writeSeries(w, appendMeta(out))
}

func (s *server) prepareAuth(ctx context.Context, subject credentials.Subject, base *config.Auth) (*config.Auth, error) {
	if s.credentials == nil {
		return base, nil
	}
	return s.credentials.Apply(ctx, subject, base)
}

func writeAuthError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	var statusErr interface{ HTTPStatus() int }
	if errors.As(err, &statusErr) {
		if code := statusErr.HTTPStatus(); code != 0 {
			status = code
		}
	}
	http.Error(w, err.Error(), status)
}

// logCredentialFailure logs a provider failure without secrets. A provider
// failure describes itself through credentials.Loggable; the vault, mount, and
// item or path names it reports are config values, not secrets.
func logCredentialFailure(logger *slog.Logger, err error) {
	var loggable credentials.Loggable
	if !errors.As(err, &loggable) {
		logger.Error("credential lookup failed", "err", err)
		return
	}
	message, attrs := loggable.LogRecord()
	logger.Error(message, attrs...)
}

func (s *server) writeSeries(w http.ResponseWriter, series []promutil.Series) {
	body, err := promutil.EncodeText(series, s.helpText, s.kinds)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write(body)
}
