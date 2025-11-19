package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"

	client "vault-client-lib"

	"github.com/gorilla/mux"
)

type UserService struct {
	serviceClient *client.ServiceClient
}

type User struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type CreateUserRequest struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func NewUserService() (*UserService, error) {
	serviceClient, err := client.NewServiceClient("user-service")
	if err != nil {
		return nil, fmt.Errorf("failed to create service client: %w", err)
	}

	return &UserService{
		serviceClient: serviceClient,
	}, nil
}

func (us *UserService) createUser(w http.ResponseWriter, r *http.Request) {
	var req CreateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Create user locally (simulated)
	user := User{
		ID:    42, // Simulated ID
		Name:  req.Name,
		Email: req.Email,
	}

	// Now call the order service to create an initial order
	orderData := map[string]interface{}{
		"user_id":     user.ID,
		"product_ids": []int{1, 2}, // Default products
		"total":       99.99,
	}

	orderJSON, _ := json.Marshal(orderData)
	orderServiceURL := os.Getenv("ORDER_SERVICE_URL")
	if orderServiceURL == "" {
		orderServiceURL = "http://localhost:8082"
	}

	resp, err := us.serviceClient.MakeAuthenticatedRequest(
		"POST",
		orderServiceURL+"/orders",
		"order-service",
		orderJSON,
	)
	if err != nil {
		log.Printf("Failed to call order service: %v", err)
		http.Error(w, "Failed to create initial order", http.StatusInternalServerError)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		log.Printf("Order service returned error: %s", string(body))
		http.Error(w, "Order service error", http.StatusInternalServerError)
		return
	}

	// Return the created user
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"user":    user,
		"message": "User created successfully with initial order",
	})

	log.Printf("Created user %s and initial order", user.Name)
}

func (us *UserService) getUser(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	userID := vars["id"]

	// Simulated user lookup
	user := User{
		ID:    42,
		Name:  "John Doe",
		Email: "john@example.com",
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(user)

	log.Printf("Retrieved user %s", userID)
}

func (us *UserService) healthCheck(w http.ResponseWriter, r *http.Request) {
	// Validate our own token
	err := us.serviceClient.ValidateOwnToken()
	if err != nil {
		http.Error(w, "Service authentication failed", http.StatusServiceUnavailable)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "healthy",
		"service": "user-service",
		"auth":    "valid",
	})
}

func main() {
	userService, err := NewUserService()
	if err != nil {
		log.Fatalf("Failed to initialize user service: %v", err)
	}

	r := mux.NewRouter()

	// API endpoints
	r.HandleFunc("/health", userService.healthCheck).Methods("GET")
	r.HandleFunc("/users", userService.createUser).Methods("POST")
	r.HandleFunc("/users/{id}", userService.getUser).Methods("GET")

	// CORS middleware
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
		port = "8083"
	}

	log.Printf("User service starting on port %s", port)
	log.Fatal(http.ListenAndServe(":"+port, r))
}
