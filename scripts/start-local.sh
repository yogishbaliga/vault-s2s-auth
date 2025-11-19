#!/bin/bash

# Start all services with local Vault instance
set -e

echo "Starting Local Vault Service-to-Service Authentication"
echo "===================================================="

# Create credentials directory
mkdir -p credentials

echo "Starting Vault and services with Docker Compose..."
BUILDKIT_PROGRESS=plain docker-compose -f docker-compose.local.yml build
BUILDKIT_PROGRESS=plain docker-compose -f docker-compose.local.yml up -d

echo ""
echo "Waiting for Vault setup to complete..."
sleep 15

# Check if setup completed
if [[ -f credentials/setup-summary.txt ]]; then
    echo ""
    echo "✅ Vault setup completed successfully!"
    cat credentials/setup-summary.txt
else
    echo "⚠️  Setup may still be in progress. Waiting a bit more..."
    sleep 10
fi

echo ""
echo "Waiting for all services to start..."
sleep 10

echo ""
echo "Service Status:"
echo "==============="

# Check service health
echo -n "Vault: "
if curl -s http://localhost:8200/v1/sys/health > /dev/null 2>&1; then
    echo "✅ Running"
else
    echo "❌ Not responding"
fi

echo -n "Token Service: "
if curl -s http://localhost:8080/health > /dev/null 2>&1; then
    echo "✅ Running"
else
    echo "❌ Not responding"
fi

echo -n "Token Manager: "
if curl -s http://localhost:8081/health > /dev/null 2>&1; then
    echo "✅ Running"
else
    echo "❌ Not responding"
fi

echo -n "Order Service: "
if curl -s http://localhost:8082/health > /dev/null 2>&1; then
    echo "✅ Running"
else
    echo "❌ Not responding"
fi

echo -n "User Service: "
if curl -s http://localhost:8083/health > /dev/null 2>&1; then
    echo "✅ Running"
else
    echo "❌ Not responding"
fi

echo ""
echo "Service Endpoints:"
echo "=================="
echo "Vault UI:       http://localhost:8200/ui (Token: myroot)"
echo "Token Service:  http://localhost:8080"
echo "Token Manager:  http://localhost:8081"
echo "Order Service:  http://localhost:8082"
echo "User Service:   http://localhost:8083"

echo ""
echo "Environment Variables:"
echo "======================"
echo "export VAULT_ADDR=\"http://localhost:8200\""
echo "export VAULT_TOKEN=\"myroot\""

echo ""
echo "To test the system:"
echo "==================="
echo "# Set environment for local testing"
echo "export VAULT_ADDR=\"http://localhost:8200\""
echo "export VAULT_TOKEN=\"myroot\""
echo ""
echo "./test/test-flow-local.sh     # Run integration tests"
echo "./test/load-test.sh           # Run load tests"

echo ""
echo "To stop services:"
echo "=================="
echo "docker-compose -f docker-compose.local.yml down"

echo ""
echo "To view logs:"
echo "============="
echo "docker-compose -f docker-compose.local.yml logs -f [service-name]"

echo ""
echo "Vault CLI commands:"
echo "==================="
echo "vault status"
echo "vault auth list"
echo "vault policy list"
