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

type TokenManager struct {
	vaultClient     *api.Client
	tokenServiceURL string
}

type RevokeRequest struct {
	Token         string `json:"token,omitempty"`
	TokenID       string `json:"token_id,omitempty"`
	ClientService string `json:"client_service,omitempty"`
	ServerService string `json:"server_service,omitempty"`
	RevokeAll     bool   `json:"revoke_all,omitempty"`
}

type RevokeResponse struct {
	Status            string   `json:"status"`
	Message           string   `json:"message"`
	RevokedTokens     int      `json:"revoked_tokens,omitempty"`
	FailedRevocations []string `json:"failed_revocations,omitempty"`
}

type TokenInfo struct {
	TokenID       string    `json:"token_id"`
	ClientService string    `json:"client_service"`
	ServerService string    `json:"server_service"`
	CreatedAt     time.Time `json:"created_at"`
	ExpiresAt     time.Time `json:"expires_at"`
	Active        bool      `json:"active"`
}

func NewTokenManager() (*TokenManager, error) {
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

	tokenServiceURL := os.Getenv("TOKEN_SERVICE_URL")
	if tokenServiceURL == "" {
		tokenServiceURL = "http://localhost:8080"
	}

	return &TokenManager{
		vaultClient:     client,
		tokenServiceURL: tokenServiceURL,
	}, nil
}

// RevokeToken revokes a specific token
func (tm *TokenManager) revokeToken(w http.ResponseWriter, r *http.Request) {
	var req RevokeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	var response RevokeResponse
	var revokedCount int
	var failedRevocations []string

	if req.RevokeAll {
		// Revoke all tokens for a service pair
		count, failed, err := tm.revokeAllTokensForServicePair(req.ClientService, req.ServerService)
		if err != nil {
			http.Error(w, "Failed to revoke tokens: "+err.Error(), http.StatusInternalServerError)
			return
		}
		revokedCount = count
		failedRevocations = failed
	} else {
		// Revoke specific token
		token := req.Token
		if token == "" {
			token = req.TokenID
		}

		if token == "" {
			http.Error(w, "token, token_id, or revoke_all must be specified", http.StatusBadRequest)
			return
		}

		err := tm.revokeSingleToken(token)
		if err != nil {
			failedRevocations = append(failedRevocations, token[:10]+"...")
		} else {
			revokedCount = 1
		}
	}

	response = RevokeResponse{
		Status:            "success",
		Message:           fmt.Sprintf("Successfully revoked %d tokens", revokedCount),
		RevokedTokens:     revokedCount,
		FailedRevocations: failedRevocations,
	}

	if len(failedRevocations) > 0 {
		response.Status = "partial_success"
		response.Message = fmt.Sprintf("Revoked %d tokens, %d failed", revokedCount, len(failedRevocations))
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)

	log.Printf("Revoked %d tokens, %d failed", revokedCount, len(failedRevocations))
}

func (tm *TokenManager) revokeSingleToken(token string) error {
	// First, mark token as inactive in KV store
	err := tm.markTokenInactive(token)
	if err != nil {
		log.Printf("Failed to mark token as inactive in KV store: %v", err)
	}

	// Revoke the token in Vault
	err = tm.vaultClient.Auth().Token().RevokeTree(token)
	if err != nil {
		return fmt.Errorf("failed to revoke token in vault: %w", err)
	}

	return nil
}

func (tm *TokenManager) revokeAllTokensForServicePair(clientService, serverService string) (int, []string, error) {
	if clientService == "" || serverService == "" {
		return 0, nil, fmt.Errorf("client_service and server_service are required for revoke_all")
	}

	// List all tokens for this service pair
	tokens, err := tm.getTokensForServicePair(clientService, serverService)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to list tokens: %w", err)
	}

	var revokedCount int
	var failedRevocations []string

	for _, tokenInfo := range tokens {
		if !tokenInfo.Active {
			continue // Skip already inactive tokens
		}

		err := tm.revokeSingleToken(tokenInfo.TokenID)
		if err != nil {
			failedRevocations = append(failedRevocations, tokenInfo.TokenID[:10]+"...")
		} else {
			revokedCount++
		}
	}

	return revokedCount, failedRevocations, nil
}

func (tm *TokenManager) markTokenInactive(token string) error {
	// Try to lookup token metadata to find the KV path
	tempClient, err := tm.vaultClient.Clone()
	if err != nil {
		return err
	}
	tempClient.SetToken(token)

	resp, err := tempClient.Logical().Read("auth/token/lookup-self")
	if err != nil {
		return fmt.Errorf("failed to lookup token: %w", err)
	}

	if resp == nil || resp.Data == nil {
		return fmt.Errorf("invalid token response")
	}

	metadata, ok := resp.Data["metadata"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("token missing metadata")
	}

	clientService, ok := metadata["client_service"].(string)
	if !ok {
		return fmt.Errorf("token missing client_service metadata")
	}

	serverService, ok := metadata["server_service"].(string)
	if !ok {
		return fmt.Errorf("token missing server_service metadata")
	}

	// Update KV store to mark token as inactive
	kvPath := fmt.Sprintf("service-tokens/data/%s/%s", clientService, serverService)

	// Read current data
	kvResp, err := tm.vaultClient.Logical().Read(kvPath)
	if err != nil {
		return fmt.Errorf("failed to read token info from KV: %w", err)
	}

	if kvResp != nil && kvResp.Data != nil {
		data, ok := kvResp.Data["data"].(map[string]interface{})
		if ok {
			// Mark as inactive
			data["active"] = false
			data["revoked_at"] = time.Now().Unix()

			// Write back to KV store
			_, err = tm.vaultClient.Logical().Write(kvPath, map[string]interface{}{
				"data": data,
			})
			if err != nil {
				return fmt.Errorf("failed to update token status in KV: %w", err)
			}
		}
	}

	return nil
}

func (tm *TokenManager) getTokensForServicePair(clientService, serverService string) ([]TokenInfo, error) {
	kvPath := fmt.Sprintf("service-tokens/data/%s/%s", clientService, serverService)

	resp, err := tm.vaultClient.Logical().Read(kvPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read token info: %w", err)
	}

	var tokens []TokenInfo

	if resp != nil && resp.Data != nil {
		data, ok := resp.Data["data"].(map[string]interface{})
		if ok {
			tokenID, _ := data["token_id"].(string)
			active, _ := data["active"].(bool)
			createdAt, _ := data["created_at"].(int64)
			expiresAt, _ := data["expires_at"].(int64)

			token := TokenInfo{
				TokenID:       tokenID,
				ClientService: clientService,
				ServerService: serverService,
				CreatedAt:     time.Unix(createdAt, 0),
				ExpiresAt:     time.Unix(expiresAt, 0),
				Active:        active,
			}
			tokens = append(tokens, token)
		}
	}

	return tokens, nil
}

// ListActiveTokens lists all active tokens
func (tm *TokenManager) listActiveTokens(w http.ResponseWriter, r *http.Request) {
	// Get query parameters
	clientService := r.URL.Query().Get("client_service")
	serverService := r.URL.Query().Get("server_service")

	var allTokens []TokenInfo

	if clientService != "" && serverService != "" {
		// Get tokens for specific service pair
		tokens, err := tm.getTokensForServicePair(clientService, serverService)
		if err != nil {
			http.Error(w, "Failed to list tokens: "+err.Error(), http.StatusInternalServerError)
			return
		}
		allTokens = tokens
	} else {
		// List all service pairs and their tokens
		resp, err := tm.vaultClient.Logical().List("service-tokens/metadata/")
		if err != nil {
			http.Error(w, "Failed to list service tokens: "+err.Error(), http.StatusInternalServerError)
			return
		}

		if resp != nil && resp.Data != nil {
			if keys, ok := resp.Data["keys"].([]interface{}); ok {
				for _, key := range keys {
					if keyStr, ok := key.(string); ok {
						// List tokens for each client service
						clientTokens, err := tm.listTokensForClient(keyStr)
						if err != nil {
							log.Printf("Failed to list tokens for client %s: %v", keyStr, err)
							continue
						}
						allTokens = append(allTokens, clientTokens...)
					}
				}
			}
		}
	}

	// Filter for active tokens only
	var activeTokens []TokenInfo
	for _, token := range allTokens {
		if token.Active && time.Now().Before(token.ExpiresAt) {
			activeTokens = append(activeTokens, token)
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"active_tokens": activeTokens,
		"count":         len(activeTokens),
	})
}

func (tm *TokenManager) listTokensForClient(clientService string) ([]TokenInfo, error) {
	// Remove trailing slash from client service name
	clientService = strings.TrimSuffix(clientService, "/")

	resp, err := tm.vaultClient.Logical().List(fmt.Sprintf("service-tokens/metadata/%s/", clientService))
	if err != nil {
		return nil, err
	}

	var tokens []TokenInfo

	if resp != nil && resp.Data != nil {
		if keys, ok := resp.Data["keys"].([]interface{}); ok {
			for _, key := range keys {
				if keyStr, ok := key.(string); ok {
					serverService := strings.TrimSuffix(keyStr, "/")
					serviceTokens, err := tm.getTokensForServicePair(clientService, serverService)
					if err != nil {
						log.Printf("Failed to get tokens for %s -> %s: %v", clientService, serverService, err)
						continue
					}
					tokens = append(tokens, serviceTokens...)
				}
			}
		}
	}

	return tokens, nil
}

func (tm *TokenManager) healthCheck(w http.ResponseWriter, r *http.Request) {
	// Check Vault connection
	_, err := tm.vaultClient.Logical().Read("auth/token/lookup-self")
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
	tokenManager, err := NewTokenManager()
	if err != nil {
		log.Fatalf("Failed to initialize token manager: %v", err)
	}

	r := mux.NewRouter()

	// API endpoints
	r.HandleFunc("/health", tokenManager.healthCheck).Methods("GET")
	r.HandleFunc("/tokens/revoke", tokenManager.revokeToken).Methods("POST")
	r.HandleFunc("/tokens/active", tokenManager.listActiveTokens).Methods("GET")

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
		port = "8081"
	}

	log.Printf("Token manager starting on port %s", port)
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
