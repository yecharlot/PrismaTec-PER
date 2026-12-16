package main

import (
	"context"
	"embed"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

//go:embed web/index.html
var web embed.FS

type server struct {
	mu    sync.Mutex
	world *world
}

func (s *server) state(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, s.world.report(context.Background(), nil, nil, false))
}

func (s *server) run(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	report, err := s.world.runScenario(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(w, report)
}

func (s *server) restart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.world.restart()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.world = next
	report := s.world.report(r.Context(), nil, nil, true)
	report.Recovered = true
	writeJSON(w, report)
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}

func main() {
	path := os.Getenv("ARKEA_AGENT_SIMULATOR_DATA")
	if path == "" {
		path = filepath.Join(".", ".arkea-agent-simulator-data")
	}
	w, err := newWorld(path)
	if err != nil {
		log.Fatal(err)
	}
	s := &server{world: w}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/state", s.state)
	mux.HandleFunc("/api/run", s.run)
	mux.HandleFunc("/api/restart", s.restart)
	mux.Handle("/", http.FileServer(http.FS(web)))
	log.Printf("ARKEA persistent-agent simulator: http://127.0.0.1:8790")
	err = http.ListenAndServe("127.0.0.1:8790", mux)
	_ = s.world.close()
	if err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
