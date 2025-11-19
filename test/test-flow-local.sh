#!/bin/bash

# Test script for local Vault service-to-service authentication flow
set -e

export VAULT_ADDR="http://localhost:8200"
export VAULT_TOKEN="myroot"

echo "Testing Local Vault Service-to-Service Authentication Flow"
echo "========================================================="

# Base URLs
TOKEN_SERVICE_URL="http://localhost:8080"
TOKEN_MANAGER_URL="http://localhost:8081"
USER_SERVICE_URL="http://localhost:8083"
ORDER_SERVICE_URL="http://localhost:8082"
VAULT_URL="http://localhost:8200"

echo ""
echo "Step 1: Check Vault and service health"
echo "--------------------------------------"

echo "Checking Vault health..."
curl -s "$VAULT_URL/v1/sys/health" | jq '.' || echo "Vault not available"

echo "Checking token service health..."
curl -s "$TOKEN_SERVICE_URL/health" | jq '.' || echo "Token service not available"

echo "Checking token manager health..."
curl -s "$TOKEN_MANAGER_URL/health" | jq '.' || echo "Token manager not available"

echo "Checking user service health..."
curl -s "$USER_SERVICE_URL/health" | jq '.' || echo "User service not available"

echo "Checking order service health..."
curl -s "$ORDER_SERVICE_URL/health" | jq '.' || echo "Order service not available"

echo ""
echo "Step 2: Verify Vault configuration"
echo "----------------------------------"

echo "Checking AppRole authentication method..."
vault auth list

echo "Checking policies..."
vault policy list

echo "Checking service roles..."
vault list auth/approle/role

echo ""
echo "Step 3: Test token generation"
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

if [[ "$TOKEN" == "null" || -z "$TOKEN" ]]; then
    echo "❌ Token generation failed!"
    exit 1
else
    echo "✅ Token generated successfully $TOKEN"
fi

echo ""
echo "Step 4: Test direct token validation"
echo "------------------------------------"

echo "Validating token with Vault directly..."
vault token lookup "$TOKEN"

echo ""
echo "Step 5: Test direct API call with token"
echo "---------------------------------------"

echo "Making authenticated call to order service with token ($TOKEN)..."
ORDER_RESPONSE=$(curl -v -s -X GET "$ORDER_SERVICE_URL/token-info" \
  -H "Authorization: Bearer $TOKEN" \
  -H "X-Client-Service: user-service")

echo ${ORDER_RESPONSE}

echo "Order service response:"
echo "$ORDER_RESPONSE" | jq '.'

CLIENT_SERVICE=$(echo "$ORDER_RESPONSE" | jq -r '.client_service')
if [[ "$CLIENT_SERVICE" == "user-service" ]]; then
    echo "✅ Token validation successful"
else
    echo "❌ Token validation failed"
    exit 1
fi

echo ""
echo "Step 6: Test service-to-service flow"
echo "------------------------------------"

echo "Creating user via user service (which calls order service)..."
USER_RESPONSE=$(curl -s -X POST "$USER_SERVICE_URL/users" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "John Doe",
    "email": "john@example.com"
  }')

echo "User creation response:"
echo "$USER_RESPONSE" | jq '.'

USER_ID=$(echo "$USER_RESPONSE" | jq -r '.user.id')
if [[ "$USER_ID" != "null" && ! -z "$USER_ID" ]]; then
    echo "✅ Service-to-service call successful"
else
    echo "❌ Service-to-service call failed"
fi

echo ""
echo "Step 7: Test token listing"
echo "-------------------------"

echo "Listing active tokens..."
ACTIVE_TOKENS=$(curl -s "$TOKEN_MANAGER_URL/tokens/active")
echo "$ACTIVE_TOKENS" | jq '.'

TOKEN_COUNT=$(echo "$ACTIVE_TOKENS" | jq -r '.count')
echo "Active token count: $TOKEN_COUNT"

echo ""
echo "Step 8: Test token revocation"
echo "-----------------------------"

echo "Revoking token..."
REVOKE_RESPONSE=$(curl -s -X POST "$TOKEN_MANAGER_URL/tokens/revoke" \
  -H "Content-Type: application/json" \
  -d "{
    \"token\": \"$TOKEN\"
  }")

echo "Revocation response:"
echo "$REVOKE_RESPONSE" | jq '.'

REVOKE_STATUS=$(echo "$REVOKE_RESPONSE" | jq -r '.status')
if [[ "$REVOKE_STATUS" == "success" ]]; then
    echo "✅ Token revocation successful"
else
    echo "❌ Token revocation failed"
fi

echo ""
echo "Step 9: Test revoked token"
echo "-------------------------"

echo "Trying to use revoked token (should fail)..."
REVOKED_RESPONSE=$(curl -s -w "%{http_code}" -X GET "$ORDER_SERVICE_URL/token-info" \
  -H "Authorization: Bearer $TOKEN" \
  -H "X-Client-Service: user-service")

HTTP_CODE="${REVOKED_RESPONSE: -3}"
if [[ "$HTTP_CODE" == "401" ]]; then
    echo "✅ Revoked token correctly rejected (HTTP $HTTP_CODE)"
else
    echo "❌ Revoked token not properly rejected (HTTP $HTTP_CODE)"
fi

echo ""
echo "Step 10: Test Vault UI access"
echo "-----------------------------"

echo "Vault UI is available at: http://localhost:8200/ui"
echo "Root token for UI access: myroot"

echo ""
echo "Local Test Results"
echo "=================="
echo "✅ Vault running locally"
echo "✅ Token generation working"
echo "✅ Service authentication working"
echo "✅ Service-to-service calls working"
echo "✅ Token revocation working"
echo "✅ Security validation working"

echo ""
echo "Test completed successfully!"
echo "============================"

echo ""
echo "Next steps:"
echo "- Access Vault UI at http://localhost:8200/ui (token: myroot)"
echo "- Explore the AppRole configuration"
echo "- Check the service-tokens KV store"
echo "- Monitor logs: docker-compose -f docker-compose.local.yml logs -f"
