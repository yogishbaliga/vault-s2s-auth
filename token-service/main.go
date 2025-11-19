package main

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/hashicorp/vault/api"
)

type TokenService struct {
	vaultClient *api.Client
}

type TokenRequest struct {
	ClientService string `json:"client_service"`
	ServerService string `json:"server_service"`
	TTL           string `json:"ttl,omitempty"` // Optional, defaults to 1h
}

type TokenResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	TokenID   string    `json:"token_id"`
}

type RevokeRequest struct {
	Token   string `json:"token,omitempty"`
	TokenID string `json:"token_id,omitempty"`
}

func NewTokenService() (*TokenService, error) {
	config := api.DefaultConfig()
	config.Address = os.Getenv("VAULT_ADDR")

	client, err := api.NewClient(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create vault client: %w", err)
	}

	// Authenticate using AppRole - support both env vars and files
	roleID, err := getCredential("VAULT_ROLE_ID", "VAULT_ROLE_ID_FILE")
	if err != nil {
		return nil, fmt.Errorf("failed to get role ID: %w", err)
	}

	secretID, err := getCredential("VAULT_SECRET_ID", "VAULT_SECRET_ID_FILE")
	if err != nil {
		return nil, fmt.Errorf("failed to get secret ID: %w", err)
	}

	// Login with AppRole
	resp, err := client.Logical().Write("auth/approle/login", map[string]interface{}{
		"role_id":   roleID,
		"secret_id": secretID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to login with approle: %w", err)
	}

	client.SetToken(resp.Auth.ClientToken)

	return &TokenService{vaultClient: client}, nil
}

func (ts *TokenService) generateToken(w http.ResponseWriter, r *http.Request) {
	var req TokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.ClientService == "" || req.ServerService == "" {
		http.Error(w, "client_service and server_service are required", http.StatusBadRequest)
		return
	}

	// Default TTL to 1 hour if not specified
	ttl := req.TTL
	if ttl == "" {
		ttl = "1h"
	}

	// Parse TTL to get expiration time
	duration, err := time.ParseDuration(ttl)
	if err != nil {
		http.Error(w, "Invalid TTL format", http.StatusBadRequest)
		return
	}

	// Create token with metadata
	tokenRequest := &api.TokenCreateRequest{
		TTL:      ttl,
		Policies: []string{"default"},
		Metadata: map[string]string{
			"client_service": req.ClientService,
			"server_service": req.ServerService,
			"created_at":     fmt.Sprintf("%d", time.Now().Unix()),
		},
	}

	// Create the token
	resp, err := ts.vaultClient.Auth().Token().Create(tokenRequest)
	if err != nil {
		log.Printf("Failed to create token: %v", err)
		http.Error(w, "Failed to create token", http.StatusInternalServerError)
		return
	}

	// Store token mapping in KV store for server verification
	tokenInfo := map[string]interface{}{
		"client_service": req.ClientService,
		"server_service": req.ServerService,
		"token_id":       resp.Auth.ClientToken,
		"created_at":     time.Now().Unix(),
		"expires_at":     time.Now().Add(duration).Unix(),
		"active":         true,
	}

	// Store in KV store at path: service-tokens/CLIENT_SERVICE/SERVER_SERVICE
	kvPath := fmt.Sprintf("service-tokens/data/%s/%s", req.ClientService, req.ServerService)
	_, err = ts.vaultClient.Logical().Write(kvPath, map[string]interface{}{
		"data": tokenInfo,
	})
	if err != nil {
		log.Printf("Failed to store token info: %v", err)
		// Continue anyway, as the token is created
	}

	response := TokenResponse{
		Token:     resp.Auth.ClientToken,
		ExpiresAt: time.Now().Add(duration),
		TokenID:   resp.Auth.ClientToken,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)

	log.Printf("Generated token for %s -> %s", req.ClientService, req.ServerService)
}

func (ts *TokenService) revokeToken(w http.ResponseWriter, r *http.Request) {
	var req RevokeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	token := req.Token
	if token == "" {
		token = req.TokenID
	}

	if token == "" {
		http.Error(w, "token or token_id is required", http.StatusBadRequest)
		return
	}

	// Revoke the token
	err := ts.vaultClient.Auth().Token().RevokeTree(token)
	if err != nil {
		log.Printf("Failed to revoke token: %v", err)
		http.Error(w, "Failed to revoke token", http.StatusInternalServerError)
		return
	}

	// Update KV store to mark token as revoked
	// Note: In a real implementation, you'd want to lookup the token first
	// to get the client/server service names to update the correct KV path

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "success",
		"message": "Token revoked successfully",
	})

	log.Printf("Revoked token: %s", token[:10]+"...")
}

func (ts *TokenService) listTokens(w http.ResponseWriter, r *http.Request) {
	// List all service token paths
	resp, err := ts.vaultClient.Logical().List("service-tokens/metadata/")
	if err != nil {
		log.Printf("Failed to list tokens: %v", err)
		http.Error(w, "Failed to list tokens", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"services": resp.Data["keys"],
	})
}

func (ts *TokenService) healthCheck(w http.ResponseWriter, r *http.Request) {
	// Check Vault connection
	_, err := ts.vaultClient.Logical().Read("auth/token/lookup-self")
	if err != nil {
		http.Error(w, "Vault connection failed", http.StatusServiceUnavailable)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status": "healthy",
		"vault":  "connected",
	})
}

func main() {
	tokenService, err := NewTokenService()
	if err != nil {
		log.Fatalf("Failed to initialize token service: %v", err)
	}

	r := mux.NewRouter()

	// API endpoints
	r.HandleFunc("/health", tokenService.healthCheck).Methods("GET")
	r.HandleFunc("/tokens/generate", tokenService.generateToken).Methods("POST")
	r.HandleFunc("/tokens/revoke", tokenService.revokeToken).Methods("POST")
	r.HandleFunc("/tokens/list", tokenService.listTokens).Methods("GET")

	// CORS middleware for development
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")

			if r.Method == "OPTIONS" {
				w.WriteHeader(http.StatusOK)
				return
			}

			next.ServeHTTP(w, r)
		})
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("Token service starting on port %s", port)
	log.Fatal(http.ListenAndServe(":"+port, r))
}

// getCredential reads a credential from environment variable or file
func getCredential(envVar, fileEnvVar string) (string, error) {
	// Try environment variable first
	if value := os.Getenv(envVar); value != "" {
		return value, nil
	}

	// Try file path from environment variable
	if filePath := os.Getenv(fileEnvVar); filePath != "" {
		data, err := ioutil.ReadFile(filePath)
		if err != nil {
			return "", fmt.Errorf("failed to read credential file %s: %w", filePath, err)
		}
		return strings.TrimSpace(string(data)), nil
	}

	return "", fmt.Errorf("%s or %s must be set", envVar, fileEnvVar)
}
