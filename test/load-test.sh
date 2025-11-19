#!/bin/bash

# Load test script for service-to-service authentication
set -e

echo "Load Testing Vault Service-to-Service Authentication"
echo "==================================================="

# Configuration
CONCURRENT_REQUESTS=10
TOTAL_REQUESTS=100
TOKEN_SERVICE_URL="http://localhost:8080"
ORDER_SERVICE_URL="http://localhost:8082"

echo "Configuration:"
echo "- Concurrent requests: $CONCURRENT_REQUESTS"
echo "- Total requests: $TOTAL_REQUESTS"
echo ""

# Function to generate and test token
test_token_flow() {
    local request_id=$1

    # Generate token
    token_response=$(curl -s -X POST "$TOKEN_SERVICE_URL/tokens/generate" \
      -H "Content-Type: application/json" \
      -d '{
        "client_service": "user-service",
        "server_service": "order-service",
        "ttl": "5m"
      }')

    # Extract token
    token=$(echo "$token_response" | jq -r '.token')

    if [[ "$token" == "null" || -z "$token" ]]; then
        echo "Request $request_id: Token generation failed"
        return 1
    fi

    # Test token with order service
    auth_response=$(curl -s -X GET "$ORDER_SERVICE_URL/token-info" \
      -H "Authorization: Bearer $token" \
      -H "X-Client-Service: user-service")

    client_service=$(echo "$auth_response" | jq -r '.client_service')

    if [[ "$client_service" == "user-service" ]]; then
        echo "Request $request_id: SUCCESS"
        return 0
    else
        echo "Request $request_id: Authentication failed"
        return 1
    fi
}

echo "Starting load test..."
echo ""

# Create background jobs
success_count=0
failure_count=0

for ((i=1; i<=TOTAL_REQUESTS; i++)); do
    # Limit concurrent requests
    while [ $(jobs -r | wc -l) -ge $CONCURRENT_REQUESTS ]; do
        sleep 0.1
    done

    # Start background job
    (
        if test_token_flow $i; then
            echo "1" > "/tmp/vault_test_success_$i"
        else
            echo "1" > "/tmp/vault_test_failure_$i"
        fi
    ) &

    # Progress indicator
    if [ $((i % 10)) -eq 0 ]; then
        echo "Submitted $i/$TOTAL_REQUESTS requests..."
    fi
done

# Wait for all jobs to complete
wait

echo ""
echo "Collecting results..."

# Count successes and failures
success_count=$(ls /tmp/vault_test_success_* 2>/dev/null | wc -l)
failure_count=$(ls /tmp/vault_test_failure_* 2>/dev/null | wc -l)

# Clean up temp files
rm -f /tmp/vault_test_success_* /tmp/vault_test_failure_* 2>/dev/null

echo ""
echo "Load Test Results"
echo "=================="
echo "Total requests: $TOTAL_REQUESTS"
echo "Successful: $success_count"
echo "Failed: $failure_count"
echo "Success rate: $(echo "scale=2; $success_count * 100 / $TOTAL_REQUESTS" | bc)%"

if [ $failure_count -eq 0 ]; then
    echo ""
    echo "✅ All tests passed! The system handled $TOTAL_REQUESTS concurrent requests successfully."
else
    echo ""
    echo "❌ Some tests failed. Check service logs for details."
    exit 1
fi