package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/CarrySauce/mcpager/internal/cli"
	"github.com/CarrySauce/mcpager/internal/config"
	"github.com/CarrySauce/mcpager/internal/server"
	"github.com/CarrySauce/mcpager/internal/tools"
)

func main() {
	configPath := flag.String("config", "", "TOML config path (no secrets)")
	flag.Parse()

	token := os.Getenv("MCPAGER_TOKEN")
	if token == "" {
		log.Fatal("MCPAGER_TOKEN is required and must not be stored in the config file")
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	cfg, cleanupConfigs, err := config.ResolveRuntime(cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer cleanupConfigs()

	runner, err := cli.Materialize(cfg.CLIConfigPaths())
	if err != nil {
		log.Fatal(err)
	}
	defer runner.Cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := runner.CheckVersions(ctx); err != nil {
		log.Fatal(err)
	}

	descriptions := cfg.AccountDescriptions()
	instructions := tools.Instructions(cfg.Instructions, tools.StartupAccounts(ctx, runner, descriptions))

	mcpServer := mcp.NewServer(&mcp.Implementation{
		Name:    "mcpager",
		Version: "0.5.0",
	}, &mcp.ServerOptions{
		Instructions: instructions,
	})
	mcpServer.AddReceivingMiddleware(server.RequestLog(log.Default()))
	tools.Register(mcpServer, runner, descriptions)
	handler := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return mcpServer },
		server.StreamableOptions(cfg.Listen),
	)

	httpServer := &http.Server{
		Addr:              cfg.Listen,
		Handler:           server.Routes(cfg, token, handler),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("mcpager listening on %s%s", cfg.Listen, cfg.Path)
	log.Fatal(httpServer.ListenAndServe())
}
