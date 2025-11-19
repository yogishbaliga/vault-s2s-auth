package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/vault/api"
)

// ServiceClient handles authentication and token management for client services
type ServiceClient struct {
	vaultClient     *api.Client
	tokenServiceURL string
	serviceName     string
	tokenCache      map[string]*CachedToken
	cacheMutex      sync.RWMutex
}

type CachedToken struct {
	Token     string
	ExpiresAt time.Time
}

type TokenRequest struct {
	ClientService string `json:"client_service"`
	ServerService string `json:"server_service"`
	TTL           string `json:"ttl,omitempty"`
}

type TokenResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	TokenID   string    `json:"token_id"`
}

// NewServiceClient creates a new client for service-to-service authentication
func NewServiceClient(serviceName string) (*ServiceClient, error) {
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

	return &ServiceClient{
		vaultClient:     client,
		tokenServiceURL: tokenServiceURL,
		serviceName:     serviceName,
		tokenCache:      make(map[string]*CachedToken),
	}, nil
}

// GetTokenForService retrieves or generates a token for communicating with the target service
func (sc *ServiceClient) GetTokenForService(targetService string) (string, error) {
	sc.cacheMutex.RLock()
	cached, exists := sc.tokenCache[targetService]
	sc.cacheMutex.RUnlock()

	// Check if cached token is still valid (with 5 minute buffer)
	if exists && time.Now().Add(5*time.Minute).Before(cached.ExpiresAt) {
		return cached.Token, nil
	}

	// Need to get a new token
	return sc.requestNewToken(targetService)
}

func (sc *ServiceClient) requestNewToken(targetService string) (string, error) {
	tokenReq := TokenRequest{
		ClientService: sc.serviceName,
		ServerService: targetService,
		TTL:           "1h",
	}

	reqBody, err := json.Marshal(tokenReq)
	if err != nil {
		return "", fmt.Errorf("failed to marshal token request: %w", err)
	}

	resp, err := http.Post(
		sc.tokenServiceURL+"/tokens/generate",
		"application/json",
		bytes.NewReader(reqBody),
	)
	if err != nil {
		return "", fmt.Errorf("failed to request token: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token service returned status: %d", resp.StatusCode)
	}

	var tokenResp TokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokenResp); err != nil {
		return "", fmt.Errorf("failed to decode token response: %w", err)
	}

	// Cache the token
	sc.cacheMutex.Lock()
	sc.tokenCache[targetService] = &CachedToken{
		Token:     tokenResp.Token,
		ExpiresAt: tokenResp.ExpiresAt,
	}
	sc.cacheMutex.Unlock()

	return tokenResp.Token, nil
}

// MakeAuthenticatedRequest makes an HTTP request with the appropriate service token
func (sc *ServiceClient) MakeAuthenticatedRequest(method, url, targetService string, body []byte) (*http.Response, error) {
	token, err := sc.GetTokenForService(targetService)
	if err != nil {
		return nil, fmt.Errorf("failed to get token for %s: %w", targetService, err)
	}

	var reqBody *bytes.Reader
	if body != nil {
		reqBody = bytes.NewReader(body)
	}

	req, err := http.NewRequest(method, url, reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	// Add authentication header
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Service-Token", token)
	req.Header.Set("X-Client-Service", sc.serviceName)

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	client := &http.Client{Timeout: 30 * time.Second}
	return client.Do(req)
}

// ValidateOwnToken checks if the client's own token is still valid
func (sc *ServiceClient) ValidateOwnToken() error {
	_, err := sc.vaultClient.Logical().Read("auth/token/lookup-self")
	return err
}

// RefreshAuthentication re-authenticates with Vault using AppRole
func (sc *ServiceClient) RefreshAuthentication() error {
	roleID, err := getCredential("VAULT_ROLE_ID", "VAULT_ROLE_ID_FILE")
	if err != nil {
		return fmt.Errorf("failed to get role ID: %w", err)
	}

	secretID, err := getCredential("VAULT_SECRET_ID", "VAULT_SECRET_ID_FILE")
	if err != nil {
		return fmt.Errorf("failed to get secret ID: %w", err)
	}

	resp, err := sc.vaultClient.Logical().Write("auth/approle/login", map[string]interface{}{
		"role_id":   roleID,
		"secret_id": secretID,
	})
	if err != nil {
		return fmt.Errorf("failed to refresh authentication: %w", err)
	}

	sc.vaultClient.SetToken(resp.Auth.ClientToken)

	// Clear token cache as we have a new authentication common
	sc.cacheMutex.Lock()
	sc.tokenCache = make(map[string]*CachedToken)
	sc.cacheMutex.Unlock()

	return nil
}

// ClearTokenCache clears all cached tokens (useful when tokens might be revoked)
func (sc *ServiceClient) ClearTokenCache() {
	sc.cacheMutex.Lock()
	sc.tokenCache = make(map[string]*CachedToken)
	sc.cacheMutex.Unlock()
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
