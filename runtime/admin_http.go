package per

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// AdminStatus is a read-only projection prepared by the node process.
// ConnectedPeers and KnownPeers are deliberately separate: discovery does not
// prove that a transport connection is currently established.
type AdminStatus struct {
	Identity       Identity  `json:"identity"`
	Version        uint64    `json:"version"`
	HistoryLength  int       `json:"history_length"`
	ConnectedPeers []string  `json:"connected_peers"`
	KnownPeers     []string  `json:"known_peers"`
	RootCIDs       []RootCID `json:"root_cids,omitempty"`
	ObservedAt     time.Time `json:"observed_at"`
}

// AdminSnapshotFunc must return a defensive, read-only snapshot. It is called
// for each authenticated status request and must not mutate the runtime.
type AdminSnapshotFunc func(context.Context) (AdminStatus, error)

// GenerateAdminToken creates a 256-bit bearer token suitable for local
// administrative access. Store it with owner-only filesystem permissions.
func GenerateAdminToken() (string, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(secret), nil
}

// NewAdminHandler creates a read-only HTTP handler. The caller owns the
// http.Server and must bind it to loopback unless remote access is deliberately
// designed and secured by a separate deployment layer.
func NewAdminHandler(token string, snapshot AdminSnapshotFunc) (http.Handler, error) {
	if len(token) < 43 || strings.TrimSpace(token) != token || snapshot == nil {
		return nil, ErrInvalidConfig
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(adminDashboardHTML))
	})
	mux.HandleFunc("/api/v1/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		status, err := snapshot(r.Context())
		if err != nil {
			http.Error(w, "node status unavailable", http.StatusServiceUnavailable)
			return
		}
		if status.ObservedAt.IsZero() {
			status.ObservedAt = time.Now().UTC()
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(status); err != nil {
			return
		}
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		// The dashboard shell must be loadable by a browser navigation, which
		// cannot attach a custom Authorization header. Protect the status API;
		// the dashboard itself never embeds or persists the bearer token.
		if r.URL.Path == "/" {
			mux.ServeHTTP(w, r)
			return
		}
		const prefix = "Bearer "
		header := r.Header.Get("Authorization")
		provided := ""
		if strings.HasPrefix(header, prefix) {
			provided = strings.TrimPrefix(header, prefix)
		}
		if subtle.ConstantTimeCompare([]byte(provided), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}), nil
}


const adminDashboardHTML = `<!doctype html>
<html lang="es">
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>PER · Nodo</title>
<style>
:root{color-scheme:dark;font:16px system-ui;background:#10151d;color:#e8edf4}
body{max-width:900px;margin:0 auto;padding:24px}h1{font-size:1.5rem}
.card{background:#1b2430;border:1px solid #334155;border-radius:12px;padding:16px;margin:12px 0}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:12px}
small,.muted{color:#9aa9bb}pre{white-space:pre-wrap;overflow-wrap:anywhere}
button{padding:10px 14px;border:0;border-radius:8px;background:#8ab4f8;color:#102033;font-weight:600}
input{padding:10px;width:min(100%,420px);background:#10151d;color:inherit;border:1px solid #526174;border-radius:8px}
</style></head>
<body>
<h1>PrismaTec PER · Administrador del nodo</h1>
<p class="muted">Consola de solo lectura · La interfaz no modifica entidades ni custodia.</p>
<div class="card"><label for="token">Token administrativo</label><p><input id="token" type="password" autocomplete="off" placeholder="Token local de 256 bits"></p><button id="connect">Consultar nodo</button> <span id="message" class="muted"></span></div>
<div id="view" hidden>
<div class="grid">
<section class="card"><small>RootCID</small><pre id="root"></pre></section>
<section class="card"><small>NodeID · Custodia</small><pre id="node"></pre></section>
<section class="card"><small>PeerID · Transporte</small><pre id="peer"></pre></section>
<section class="card"><small>Versión / historial</small><pre id="version"></pre></section>
<section class="card"><small>Conexiones activas</small><pre id="connected"></pre></section>
<section class="card"><small>Peers conocidos</small><pre id="known"></pre></section>
</div><section class="card"><small>Entidades locales</small><pre id="roots"></pre></section><p class="muted" id="observed"></p>
</div>
<script>
const $=id=>document.getElementById(id);
$("connect").addEventListener("click",async()=>{
 const token=$("token").value.trim(); $("message").textContent="Consultando…";
 try{
  const response=await fetch("/api/v1/status",{headers:{Authorization:"Bearer "+token},cache:"no-store"});
  if(!response.ok)throw new Error(response.status===401?"Token incorrecto":"Nodo no disponible ("+response.status+")");
  const s=await response.json();
  $("root").textContent=s.identity.root_cid||"—";
  $("node").textContent=s.identity.node_id||"—";
  $("peer").textContent=s.identity.peer_id||"—";
  $("version").textContent=s.version+" / "+s.history_length;
  $("connected").textContent=(s.connected_peers||[]).join("\n")||"Ninguno";
  $("known").textContent=(s.known_peers||[]).join("\n")||"Ninguno";
  $("roots").textContent=(s.root_cids||[]).join("\n")||"No informado";
  $("observed").textContent="Actualizado: "+s.observed_at;
  $("view").hidden=false;$("message").textContent="Estado recibido.";
 }catch(e){$("view").hidden=true;$("message").textContent=e.message;}
});
</script></body></html>`
