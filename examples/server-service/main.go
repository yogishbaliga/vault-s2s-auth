package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"

	server "vault-server-lib"

	"github.com/gorilla/mux"
)

type OrderService struct {
	verifier   *server.TokenVerifier
	middleware *server.AuthenticationMiddleware
}

type Order struct {
	ID         int     `json:"id"`
	UserID     int     `json:"user_id"`
	ProductIDs []int   `json:"product_ids"`
	Total      float64 `json:"total"`
	Status     string  `json:"status"`
}

type CreateOrderRequest struct {
	UserID     int     `json:"user_id"`
	ProductIDs []int   `json:"product_ids"`
	Total      float64 `json:"total"`
}

func NewOrderService() (*OrderService, error) {
	verifier, err := server.NewTokenVerifier("order-service")
	if err != nil {
		return nil, fmt.Errorf("failed to create token verifier: %w", err)
	}

	middleware := server.NewAuthenticationMiddleware(verifier)

	// Configure service access permissions
	// Only user-service can create orders
	middleware.RequireServiceAccess("/orders", []string{"user-service"})

	// Any authenticated service can read orders (for this example)
	// In production, you'd want more granular permissions

	return &OrderService{
		verifier:   verifier,
		middleware: middleware,
	}, nil
}

func (os *OrderService) createOrder(w http.ResponseWriter, r *http.Request) {
	var req CreateOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Get the client service that made this request
	clientService := server.GetClientServiceFromRequest(r)

	// Create order (simulated)
	order := Order{
		ID:         123, // Simulated ID
		UserID:     req.UserID,
		ProductIDs: req.ProductIDs,
		Total:      req.Total,
		Status:     "pending",
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(order)

	log.Printf("Created order %d for user %d (requested by %s)", order.ID, order.UserID, clientService)
}

func (os *OrderService) getOrder(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	orderID := vars["id"]

	// Get the client service that made this request
	clientService := server.GetClientServiceFromRequest(r)

	// Simulated order lookup
	id, _ := strconv.Atoi(orderID)
	order := Order{
		ID:         id,
		UserID:     42,
		ProductIDs: []int{1, 2, 3},
		Total:      99.99,
		Status:     "completed",
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(order)

	log.Printf("Retrieved order %s (requested by %s)", orderID, clientService)
}

func (os *OrderService) listOrders(w http.ResponseWriter, r *http.Request) {
	// Get the client service that made this request
	clientService := server.GetClientServiceFromRequest(r)

	// Simulated orders list
	orders := []Order{
		{ID: 1, UserID: 42, ProductIDs: []int{1}, Total: 29.99, Status: "completed"},
		{ID: 2, UserID: 42, ProductIDs: []int{2, 3}, Total: 59.99, Status: "pending"},
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"orders": orders,
		"count":  len(orders),
	})

	log.Printf("Listed orders (requested by %s)", clientService)
}

func (os *OrderService) healthCheck(w http.ResponseWriter, r *http.Request) {
	// This endpoint doesn't require authentication (handled in middleware)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "healthy",
		"service": "order-service",
	})
}

func (os *OrderService) tokenInfo(w http.ResponseWriter, r *http.Request) {
	// This endpoint shows token information for debugging
	clientService := server.GetClientServiceFromRequest(r)
	tokenValidUntil := r.Header.Get("X-Token-Valid-Until")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"client_service":    clientService,
		"server_service":    "order-service",
		"token_valid_until": tokenValidUntil,
		"message":           "Token is valid",
	})
}

func main() {
	orderService, err := NewOrderService()
	if err != nil {
		log.Fatalf("Failed to initialize order service: %v", err)
	}

	r := mux.NewRouter()

	// Protected routes (require authentication)
	protected := r.PathPrefix("").Subrouter()
	protected.Use(orderService.middleware.Middleware)

	protected.HandleFunc("/orders", orderService.createOrder).Methods("POST")
	protected.HandleFunc("/orders", orderService.listOrders).Methods("GET")
	protected.HandleFunc("/orders/{id}", orderService.getOrder).Methods("GET")
	protected.HandleFunc("/token-info", orderService.tokenInfo).Methods("GET")

	// Public routes (no authentication required)
	r.HandleFunc("/health", orderService.healthCheck).Methods("GET")

	// CORS middleware
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Service-Token, X-Client-Service")

			if r.Method == "OPTIONS" {
				w.WriteHeader(http.StatusOK)
				return
			}

			next.ServeHTTP(w, r)
		})
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8082"
	}

	log.Printf("Order service starting on port %s", port)
	log.Fatal(http.ListenAndServe(":"+port, r))
}
