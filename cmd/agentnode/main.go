// Command agentnode runs one AgentBotInterComm node: a single binary that is
// both sender and receiver (SPEC §1.1), serving the REST inter-node door and
// the local MCP door on one port.
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"agentbotintercomm/internal/core"
	"agentbotintercomm/internal/httpapi"
)

func main() {
	cfgPath := flag.String("config", "", "path to the node config JSON file")
	flag.Parse()
	if *cfgPath == "" {
		fmt.Fprintln(os.Stderr, "usage: agentnode --config node.json")
		os.Exit(2)
	}
	cfg, err := core.LoadConfig(*cfgPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	node, err := core.New(cfg)
	if err != nil {
		log.Fatalf("node: %v", err)
	}
	node.Start()
	srv := httpapi.New(node)
	server := &http.Server{Addr: cfg.Listen, Handler: srv.Mux}
	go func() {
		log.Printf("node %s listening on %s (db %s)", cfg.NodeID, cfg.Listen, cfg.DBPath)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Printf("node %s stopping", cfg.NodeID)
	node.Stop()
	_ = server.Close()
	_ = node.Store.Close()
}
