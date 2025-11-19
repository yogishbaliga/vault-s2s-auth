package server

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/vault/api"
)

// TokenVerifier handles server-side token verification
type TokenVerifier struct {
	vaultClient    *api.Client
	serviceName    string
	tokenInfoCache map[string]*CachedTokenInfo
	cacheMutex     sync.RWMutex
}

type CachedTokenInfo struct {
	ClientService string
	ServerService string
	Valid         bool
	ExpiresAt     time.Time
	CachedAt      time.Time
}

type AuthenticationMiddleware struct {
	verifier      *TokenVerifier
	requiredPerms map[string][]string // endpoint -> required client services
}

// NewTokenVerifier creates a new token verifier for server services
func NewTokenVerifier(serviceName string) (*TokenVerifier, error) {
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

	return &TokenVerifier{
		vaultClient:    client,
		serviceName:    serviceName,
		tokenInfoCache: make(map[string]*CachedTokenInfo),
	}, nil
}

// VerifyToken validates an incoming service token
func (tv *TokenVerifier) VerifyToken(token string, expectedClientService string) (*CachedTokenInfo, error) {
	// Check cache first (with 1 minute TTL for negative caching)
	tv.cacheMutex.RLock()
	cached, exists := tv.tokenInfoCache[token]
	tv.cacheMutex.RUnlock()

	if exists && time.Now().Sub(cached.CachedAt) < 5*time.Minute {
		if !cached.Valid {
			return nil, fmt.Errorf("token is invalid (cached)")
		}
		if expectedClientService != "" && cached.ClientService != expectedClientService {
			return nil, fmt.Errorf("token is for wrong client service: expected %s, got %s", expectedClientService, cached.ClientService)
		}
		return cached, nil
	}

	// Verify token with Vault
	tokenInfo, err := tv.verifyWithVault(token, expectedClientService)
	if err != nil {
		// Cache negative result for a short time
		tv.cacheMutex.Lock()
		tv.tokenInfoCache[token] = &CachedTokenInfo{
			Valid:    false,
			CachedAt: time.Now(),
		}
		tv.cacheMutex.Unlock()
		return nil, err
	}

	// Cache positive result
	tv.cacheMutex.Lock()
	tv.tokenInfoCache[token] = tokenInfo
	tv.cacheMutex.Unlock()

	return tokenInfo, nil
}

func (tv *TokenVerifier) verifyWithVault(token string, expectedClientService string) (*CachedTokenInfo, error) {
	// Create a temporary client with the provided token
	tempClient, err := tv.vaultClient.Clone()
	if err != nil {
		return nil, err
	}
	tempClient.SetToken(token)

	// Try to lookup the token
	resp, err := tempClient.Logical().Read("auth/token/lookup-self")
	if err != nil {
		return nil, fmt.Errorf("token validation failed: %w", err)
	}

	if resp == nil || resp.Data == nil {
		return nil, fmt.Errorf("invalid token response")
	}

	b, _ := json.MarshalIndent(resp.Data, "", "  ")
	log.Printf("response froom lookup self: %s", string(b))

	// Extract token metadata
	metadata, ok := resp.Data["meta"].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("token missing required metadata")
	}

	clientService, ok := metadata["client_service"].(string)
	if !ok {
		return nil, fmt.Errorf("token missing client_service metadata")
	}

	serverService, ok := metadata["server_service"].(string)
	if !ok {
		return nil, fmt.Errorf("token missing server_service metadata")
	}

	// Verify this token is for our service
	if serverService != tv.serviceName {
		return nil, fmt.Errorf("token is for wrong server service: expected %s, got %s", tv.serviceName, serverService)
	}

	// Verify expected client service if specified
	if expectedClientService != "" && clientService != expectedClientService {
		return nil, fmt.Errorf("token is for wrong client service: expected %s, got %s", expectedClientService, clientService)
	}

	// Check token expiration
	ttl, ok := resp.Data["ttl"]
	if !ok {
		return nil, fmt.Errorf("token missing TTL information")
	}
	ttlInt, _ := ttl.(json.Number).Int64()

	if ttlInt <= 0 {
		return nil, fmt.Errorf("token has expired")
	}

	// Also verify against KV store for additional validation
	kvPath := fmt.Sprintf("service-tokens/data/%s/%s", clientService, serverService)
	kvResp, err := tv.vaultClient.Logical().Read(kvPath)
	if err != nil {
		// KV lookup failed, but token lookup succeeded - log and continue
		// In production, you might want stricter validation
		fmt.Printf("Warning: KV lookup failed for token: %v\n", err)
	} else if kvResp != nil && kvResp.Data != nil {
		data, ok := kvResp.Data["data"].(map[string]interface{})
		if ok {
			active, exists := data["active"].(bool)
			if exists && !active {
				return nil, fmt.Errorf("token has been deactivated")
			}
		}
	}

	expiresAt := time.Now().Add(time.Duration(ttlInt) * time.Second)

	return &CachedTokenInfo{
		ClientService: clientService,
		ServerService: serverService,
		Valid:         true,
		ExpiresAt:     expiresAt,
		CachedAt:      time.Now(),
	}, nil
}

// ExtractTokenFromRequest extracts the service token from an HTTP request
func (tv *TokenVerifier) ExtractTokenFromRequest(r *http.Request) string {
	// Try X-Service-Token header first
	if token := r.Header.Get("X-Service-Token"); token != "" {
		return token
	}

	// Try Authorization header
	if auth := r.Header.Get("Authorization"); auth != "" {
		if strings.HasPrefix(auth, "Bearer ") {
			return strings.TrimPrefix(auth, "Bearer ")
		}
	}

	return ""
}

// NewAuthenticationMiddleware creates HTTP middleware for token verification
func NewAuthenticationMiddleware(verifier *TokenVerifier) *AuthenticationMiddleware {
	return &AuthenticationMiddleware{
		verifier:      verifier,
		requiredPerms: make(map[string][]string),
	}
}

// RequireServiceAccess configures which client services can access specific endpoints
func (am *AuthenticationMiddleware) RequireServiceAccess(endpoint string, allowedServices []string) {
	am.requiredPerms[endpoint] = allowedServices
}

// Middleware returns an HTTP middleware function that verifies service tokens
func (am *AuthenticationMiddleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Skip authentication for health check endpoints
		if r.URL.Path == "/health" || r.URL.Path == "/ready" {
			next.ServeHTTP(w, r)
			return
		}

		// Extract token from request
		token := am.verifier.ExtractTokenFromRequest(r)
		if token == "" {
			http.Error(w, "Missing authentication token", http.StatusUnauthorized)
			return
		}

		// Check if this endpoint has specific service requirements
		allowedServices := am.requiredPerms[r.URL.Path]
		expectedClient := ""
		if len(allowedServices) == 1 {
			expectedClient = allowedServices[0]
		}

		// Verify token
		log.Printf("token %s expected client %s", token, expectedClient)
		tokenInfo, err := am.verifier.VerifyToken(token, expectedClient)
		if err != nil {
			http.Error(w, "Invalid authentication token: "+err.Error(), http.StatusUnauthorized)
			return
		}

		// Check service permissions for this endpoint
		if len(allowedServices) > 0 {
			allowed := false
			for _, service := range allowedServices {
				if tokenInfo.ClientService == service {
					allowed = true
					break
				}
			}
			if !allowed {
				http.Error(w, fmt.Sprintf("Service %s not authorized for this endpoint", tokenInfo.ClientService), http.StatusForbidden)
				return
			}
		}

		// Add client service info to request common for handlers to use
		r.Header.Set("X-Client-Service", tokenInfo.ClientService)
		r.Header.Set("X-Token-Valid-Until", tokenInfo.ExpiresAt.Format(time.RFC3339))

		next.ServeHTTP(w, r)
	})
}

// ClearTokenCache clears the token verification cache
func (tv *TokenVerifier) ClearTokenCache() {
	tv.cacheMutex.Lock()
	tv.tokenInfoCache = make(map[string]*CachedTokenInfo)
	tv.cacheMutex.Unlock()
}

// GetClientServiceFromRequest extracts the verified client service name from request headers
func GetClientServiceFromRequest(r *http.Request) string {
	return r.Header.Get("X-Client-Service")
}

// RefreshAuthentication re-authenticates the verifier with Vault
func (tv *TokenVerifier) RefreshAuthentication() error {
	roleID, err := getCredential("VAULT_ROLE_ID", "VAULT_ROLE_ID_FILE")
	if err != nil {
		return fmt.Errorf("failed to get role ID: %w", err)
	}

	secretID, err := getCredential("VAULT_SECRET_ID", "VAULT_SECRET_ID_FILE")
	if err != nil {
		return fmt.Errorf("failed to get secret ID: %w", err)
	}

	resp, err := tv.vaultClient.Logical().Write("auth/approle/login", map[string]interface{}{
		"role_id":   roleID,
		"secret_id": secretID,
	})
	if err != nil {
		return fmt.Errorf("failed to refresh authentication: %w", err)
	}

	tv.vaultClient.SetToken(resp.Auth.ClientToken)

	// Clear cache after re-authentication
	tv.ClearTokenCache()

	return nil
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
