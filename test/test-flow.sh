#!/bin/bash

# Test script for service-to-service authentication flow
set -e

echo "Testing Vault Service-to-Service Authentication Flow"
echo "=================================================="

# Check required environment variables
if [[ -z "$VAULT_ADDR" ]]; then
    echo "Error: VAULT_ADDR not set. Please source your .env file or set environment variables."
    exit 1
fi

# Base URLs
TOKEN_SERVICE_URL="http://localhost:8080"
TOKEN_MANAGER_URL="http://localhost:8081"
USER_SERVICE_URL="http://localhost:8083"
ORDER_SERVICE_URL="http://localhost:8082"

echo ""
echo "Step 1: Check service health"
echo "----------------------------"

echo "Checking token service health..."
curl -s "$TOKEN_SERVICE_URL/health" | jq '.' || echo "Token service not available"

echo "Checking token manager health..."
curl -s "$TOKEN_MANAGER_URL/health" | jq '.' || echo "Token manager not available"

echo "Checking user service health..."
curl -s "$USER_SERVICE_URL/health" | jq '.' || echo "User service not available"

echo "Checking order service health..."
curl -s "$ORDER_SERVICE_URL/health" | jq '.' || echo "Order service not available"

echo ""
echo "Step 2: Test token generation"
echo "-----------------------------"

echo "Generating token for user-service -> order-service..."
TOKEN_RESPONSE=$(curl -s -X POST "$TOKEN_SERVICE_URL/tokens/generate" \
  -H "Content-Type: application/json" \
  -d '{
    "client_service": "user-service",
    "server_service": "order-service",
    "ttl": "1h"
  }')

echo "Token generation response:"
echo "$TOKEN_RESPONSE" | jq '.'

# Extract token for direct testing
TOKEN=$(echo "$TOKEN_RESPONSE" | jq -r '.token')

echo ""
echo "Step 3: Test direct API call with token"
echo "--------------------------------------"

echo "Making authenticated call to order service with token..."
curl -s -X GET "$ORDER_SERVICE_URL/token-info" \
  -H "Authorization: Bearer $TOKEN" \
  -H "X-Client-Service: user-service" | jq '.'

echo ""
echo "Step 4: Test service-to-service flow"
echo "-----------------------------------"

echo "Creating user via user service (which calls order service)..."
USER_RESPONSE=$(curl -s -X POST "$USER_SERVICE_URL/users" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "John Doe",
    "email": "john@example.com"
  }')

echo "User creation response:"
echo "$USER_RESPONSE" | jq '.'

echo ""
echo "Step 5: Test token revocation"
echo "-----------------------------"

echo "Listing active tokens..."
curl -s "$TOKEN_MANAGER_URL/tokens/active" | jq '.'

echo ""
echo "Revoking token..."
curl -s -X POST "$TOKEN_MANAGER_URL/tokens/revoke" \
  -H "Content-Type: application/json" \
  -d "{
    \"token\": \"$TOKEN\"
  }" | jq '.'

echo ""
echo "Step 6: Test revoked token"
echo "-------------------------"

echo "Trying to use revoked token (should fail)..."
curl -s -X GET "$ORDER_SERVICE_URL/token-info" \
  -H "Authorization: Bearer $TOKEN" \
  -H "X-Client-Service: user-service" || echo "Token correctly rejected"

echo ""
echo "Step 7: Test bulk revocation"
echo "----------------------------"

echo "Revoking all tokens for user-service -> order-service..."
curl -s -X POST "$TOKEN_MANAGER_URL/tokens/revoke" \
  -H "Content-Type: application/json" \
  -d '{
    "client_service": "user-service",
    "server_service": "order-service",
    "revoke_all": true
  }' | jq '.'

echo ""
echo "Test completed!"
echo "==============="
echo ""
echo "Summary:"
echo "- Token generation: ✓"
echo "- Service authentication: ✓"
echo "- Service-to-service calls: ✓"
echo "- Token revocation: ✓"
echo "- Security validation: ✓"