package main

import (
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const maxRequestBody = 8 << 20 // 8 MiB is plenty for a sync batch

type apiServer struct {
	store *Store
}

// newHandler wires the API routes and the SPA/static file fallback.
func newHandler(store *Store, webDir string) http.Handler {
	api := &apiServer{store: store}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", api.handleHealth)
	mux.HandleFunc("/api/auth/register", api.handleRegister)
	mux.HandleFunc("/api/auth/login", api.handleLogin)
	mux.HandleFunc("/api/sync", api.handleSync)
	mux.HandleFunc("/api/", api.handleAPINotFound)
	mux.Handle("/", staticHandler(webDir))
	return withCORS(mux)
}

func main() {
	webDefault := os.Getenv("WEB_DIR")
	if webDefault == "" {
		webDefault = "../dist"
	}
	webDir := flag.String("web", webDefault, "directory containing the built frontend")
	flag.Parse()

	port := envOr("PORT", "8080")
	dbPath := envOr("DB_PATH", "./todo.db")

	store, err := Open(dbPath)
	if err != nil {
		log.Fatalf("open database %s: %v", dbPath, err)
	}
	defer store.Close()

	addr := ":" + strings.TrimPrefix(port, ":")
	absDB, _ := filepath.Abs(dbPath)
	absWeb, _ := filepath.Abs(*webDir)
	log.Printf("todo-sync listening on http://0.0.0.0%s db=%s web=%s", addr, absDB, absWeb)
	if err := http.ListenAndServe(addr, newHandler(store, *webDir)); err != nil {
		log.Fatalf("serve: %v", err)
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("write response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func (a *apiServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (a *apiServer) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	creds, ok := decodeCredentials(w, r)
	if !ok {
		return
	}
	token, email, err := a.store.Register(creds.Email, creds.Password)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidEmail), errors.Is(err, ErrWeakPassword):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, ErrEmailTaken):
			writeError(w, http.StatusConflict, err.Error())
		default:
			log.Printf("register: %v", err)
			writeError(w, http.StatusInternalServerError, "internal error")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token, "email": email})
}

func (a *apiServer) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	creds, ok := decodeCredentials(w, r)
	if !ok {
		return
	}
	token, email, err := a.store.Login(creds.Email, creds.Password)
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		log.Printf("login: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token, "email": email})
}

func decodeCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	var creds credentials
	if err := json.NewDecoder(r.Body).Decode(&creds); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return credentials{}, false
	}
	return creds, true
}

func (a *apiServer) handleSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	userID, ok := a.authenticate(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	var req SyncRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Cursor < 0 {
		writeError(w, http.StatusBadRequest, "invalid cursor")
		return
	}
	req.BatchID = strings.TrimSpace(req.BatchID)
	if req.BatchID == "" || len(req.BatchID) > maxBatchIDLen {
		writeError(w, http.StatusBadRequest, "invalid batchId")
		return
	}

	resp, err := a.store.Sync(userID, &req)
	if err != nil {
		if errors.Is(err, ErrUnauthorized) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		log.Printf("sync: %v", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// authenticate resolves the bearer token, writing a 401 response when it fails.
func (a *apiServer) authenticate(w http.ResponseWriter, r *http.Request) (string, bool) {
	header := r.Header.Get("Authorization")
	token := ""
	if len(header) > 7 && strings.EqualFold(header[:7], "bearer ") {
		token = strings.TrimSpace(header[7:])
	}
	userID, err := a.store.Authenticate(token)
	if err != nil {
		if !errors.Is(err, ErrUnauthorized) {
			log.Printf("authenticate: %v", err)
		}
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return "", false
	}
	return userID, true
}

func (a *apiServer) handleAPINotFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not found")
}

// withCORS allows the Vite dev server (any origin) to call the API.
func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Access-Control-Allow-Origin", "*")
		header.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		header.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		header.Set("Access-Control-Max-Age", "86400")
		header.Add("Vary", "Origin")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// staticHandler serves the built frontend, falling back to index.html so that
// client side routes work on a hard refresh.
func staticHandler(webDir string) http.Handler {
	fileServer := http.FileServer(http.Dir(webDir))
	root, err := filepath.Abs(webDir)
	if err != nil {
		root = webDir
	}
	indexFile := filepath.Join(root, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		// Clean the URL path first so ".." segments cannot escape webDir.
		rel := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if rel != "" {
			full := filepath.Join(root, filepath.FromSlash(rel))
			if isInside(root, full) {
				if info, statErr := os.Stat(full); statErr == nil && !info.IsDir() {
					setStaticHeaders(w, rel)
					fileServer.ServeHTTP(w, r)
					return
				}
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, indexFile)
	})
}

func isInside(root, target string) bool {
	if target == root {
		return true
	}
	return strings.HasPrefix(target, root+string(os.PathSeparator))
}

func setStaticHeaders(w http.ResponseWriter, rel string) {
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".webmanifest":
		w.Header().Set("Content-Type", "application/manifest+json")
	case ".js", ".mjs":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	}
	if filepath.Base(rel) == "sw.js" {
		w.Header().Set("Cache-Control", "no-cache")
	}
}
