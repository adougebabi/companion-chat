package main

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/config"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/core"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/httpapi"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/instant"
	coreworkflow "github.com/fluctlight/local-ai-companion/apps/core-go/internal/workflow"
	"github.com/redis/go-redis/v9"
	"go.temporal.io/sdk/client"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo, ReplaceAttr: instant.LogAttribute}))
	slog.SetDefault(logger)

	settings, err := config.FromEnv(os.LookupEnv)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	repository, err := core.NewPostgresRepository(ctx, settings.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer repository.Close()
	// The schema must already be at this build's migration head; startup never
	// migrates (cmd/migrate is the only schema entry).
	if err := repository.VerifySchemaHead(ctx); err != nil {
		log.Fatalf("refuse to start: %v", err)
	}
	application, err := core.NewApp(
		repository,
		settings.SettingsKey,
		settings.ServiceKey,
		settings.S3Endpoint,
		settings.S3Region,
		settings.S3AccessKey,
		settings.S3SecretKey,
		settings.S3Bucket,
		settings.S3UseSSL,
	)
	if err != nil {
		log.Fatal(err)
	}
	application.DiagnosticDebugReadEnabled = settings.DiagnosticDebugReadEnabled
	if err := application.VerifyWorkingPersonasReady(ctx); err != nil {
		log.Fatal(err)
	}
	if _, err := application.RecoverStaleModelRuns(ctx, 15*time.Minute); err != nil {
		log.Printf("recover stale model runs: %v", err)
	}
	if settings.TemporalAddr == "" {
		settings.TemporalAddr = "temporal:7233"
	}
	if settings.TemporalNS == "" {
		settings.TemporalNS = "default"
	}
	temporalClient, err := client.Dial(client.Options{HostPort: settings.TemporalAddr, Namespace: settings.TemporalNS, Identity: "fluctlight-core-api"})
	if err != nil {
		log.Fatal(err)
	}
	defer temporalClient.Close()
	application.SetWorkflowRuntime(coreworkflow.NewTemporalRuntime(temporalClient, settings.TemporalNS, "fluctlight-core-api"))
	var redisClient *redis.Client
	if redisOptions, parseErr := redis.ParseURL(settings.RedisURL); parseErr == nil {
		redisClient = redis.NewClient(redisOptions)
		application.SetRedisClient(redisClient, "go-core-api")
		redisCtx, redisCancel := context.WithTimeout(ctx, 2*time.Second)
		if pingErr := redisClient.Ping(redisCtx).Err(); pingErr != nil {
			log.Printf("Redis provider queue coordination unavailable; using local fallback: %v", pingErr)
			application.SetRedisClient(nil, "")
		}
		redisCancel()
	} else {
		log.Printf("Redis provider queue coordination disabled: %v", parseErr)
	}
	if redisClient != nil {
		defer redisClient.Close()
	}
	go application.RunSystemOneMaintenance(ctx)
	apiServer := httpapi.NewApp(application, settings.ServiceKey, logger)
	apiServer.SetBrowserBoundary(settings.TrustedOrigin, settings.SecureCookies)
	server := &http.Server{
		Addr:              settings.ListenAddress,
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       11 * time.Minute,
	}
	go func() {
		log.Printf("Go Core API listening on %s", settings.ListenAddress)
		if serveErr := server.ListenAndServe(); serveErr != nil && serveErr != http.ErrServerClosed {
			log.Printf("go Core server failed: %v", serveErr)
			cancel()
		}
	}()
	<-ctx.Done()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("go Core shutdown failed: %v", err)
	}
}
